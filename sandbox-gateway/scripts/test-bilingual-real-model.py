#!/usr/bin/env python3
"""Real-model bilingual regression: one language per process.

Starts a real Grasp server, sandbox gateway and Docker sandboxes built from
this checkout, onboards in the given language with DeepSeek Harness, then runs
one project-bound session. Verify the selected language against the original
response and keep report.json on failure.

Build the inputs as ci-agent-e2e.yml does (server, gateway, runtime bundle and
a sandbox image with deepseek_harness), then for each language:

  DEEPSEEK_API_KEY=... python3 sandbox-gateway/scripts/test-bilingual-real-model.py \
    --lang en --server <grasp-server> --gateway <gateway> \
    --runtime-bundle <sandbox-runtime.tgz> --sandbox-image <image> --output <dir>

Run the languages one after another: two gateways on one host collide on the
sandbox preview port. The key is read from the environment only.
"""
import argparse
import http.cookiejar
import http.server
import json
import os
import re
import secrets
import socket
import subprocess

from runner_fixture import remove_test_guests, runner_environment
import tempfile
import threading
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent.parent
HAN = re.compile(r'[\u4e00-\u9fff]')
WORD = re.compile(r'[A-Za-z\u4e00-\u9fff]')

COPY = {
    'zh-CN': {
        'conversation': '请先用 get_history 工具看一下本会话历史，然后用两句话告诉我：你是谁，以及你能帮我做什么。',
    },
    'en': {
        'conversation': 'First use the get_history tool to look at this session, then tell me in two sentences who you are and what you can help me with.',
    },
}


def han_share(text):
    words = WORD.findall(text or '')
    return round(len(HAN.findall(text or '')) / len(words), 3) if words else 0.0


def check_language(language, label, texts):
    """Check the original output; a rounded share can hide a single Han character."""
    text = '\n'.join(texts)
    if language == 'en' and HAN.search(text):
        raise AssertionError(f'{label} contains Chinese in the English run')
    expected = HAN if language == 'zh-CN' else re.compile('[A-Za-z]')
    if not expected.search(text):
        raise AssertionError(f'{label} has no {language} text')


def free_port():
    with socket.socket() as sock:
        sock.bind(('0.0.0.0', 0))
        return sock.getsockname()[1]


class GitHTTP(http.server.BaseHTTPRequestHandler):
    """Smart HTTP git over git-http-backend; any Basic credential is accepted."""
    root = ''

    def log_message(self, *args):
        pass

    def body(self):
        if self.headers.get('Transfer-Encoding', '').lower() == 'chunked':
            out = b''
            while True:
                size = int(self.rfile.readline().strip() or b'0', 16)
                if not size:
                    self.rfile.readline()
                    return out
                out += self.rfile.read(size)
                self.rfile.readline()
        return self.rfile.read(int(self.headers.get('Content-Length') or 0))

    def handle_git(self):
        if not self.headers.get('Authorization', '').startswith('Basic '):
            self.send_response(401)
            self.send_header('WWW-Authenticate', 'Basic realm="git"')
            self.end_headers()
            return
        path, _, query = self.path.partition('?')
        env = {**os.environ, 'GIT_PROJECT_ROOT': self.root, 'GIT_HTTP_EXPORT_ALL': '1', 'REQUEST_METHOD': self.command,
               'PATH_INFO': path, 'QUERY_STRING': query, 'CONTENT_TYPE': self.headers.get('Content-Type', ''),
               'REMOTE_USER': 'grasp', 'REMOTE_ADDR': self.client_address[0], 'GIT_HTTP_MAX_REQUEST_BUFFER': '100M'}
        data = self.body() if self.command == 'POST' else b''
        env['CONTENT_LENGTH'] = str(len(data))
        out = subprocess.run(['git', 'http-backend'], input=data, env=env, capture_output=True).stdout
        head, _, payload = out.partition(b'\r\n\r\n')
        status = 200
        headers = []
        for line in head.decode().split('\r\n'):
            key, _, value = line.partition(':')
            if key.lower() == 'status':
                status = int(value.strip().split()[0])
            elif key:
                headers.append((key, value.strip()))
        self.send_response(status)
        for key, value in headers:
            self.send_header(key, value)
        self.send_header('Content-Length', str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    do_GET = handle_git
    do_POST = handle_git


class Run:
    def __init__(self, args):
        self.args = args
        self.lang = args.lang
        self.copy = COPY[self.lang]
        self.out = Path(args.output).resolve()
        self.out.mkdir(parents=True, exist_ok=True)
        self.data = Path(tempfile.mkdtemp(prefix=f'grasp-bilingual-{self.lang}-'))
        self.base = f'http://127.0.0.1:{free_port()}'
        self.client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        self.procs, self.report = [], {'lang': self.lang, 'steps': []}

    def log(self, msg):
        line = f'[{time.strftime("%H:%M:%S")}] [{self.lang}] {msg}'
        print(line, flush=True)
        with (self.out/'progress.log').open('a') as f:
            f.write(line+'\n')

    def req(self, path, body=None, method=None):
        data = None if body is None else json.dumps(body).encode()
        r = urllib.request.Request(self.base+path, data, {'Content-Type': 'application/json', 'Accept-Language': self.lang}, method=method or ('POST' if body is not None else 'GET'))
        try:
            with self.client.open(r, timeout=60) as resp:
                raw = resp.read()
                return json.loads(raw) if raw else None
        except urllib.error.HTTPError as e:
            raise RuntimeError(f'{r.method} {path} -> {e.code} {e.read(2000).decode(errors="replace")}') from None

    def wait(self, fn, label, seconds):
        deadline = time.monotonic()+seconds
        last = None
        while time.monotonic() < deadline:
            for p in self.procs:
                if p.poll() is not None:
                    raise RuntimeError(f'a managed process exited ({p.returncode}) while waiting for {label}')
            try:
                value = fn()
                if value:
                    return value
            except (urllib.error.URLError, ConnectionError, TimeoutError) as e:
                last = e
            time.sleep(3)
        raise RuntimeError(f'timed out waiting for {label} ({last})')

    def launch(self, argv, env, name):
        handle = (self.out/f'{name}.log').open('w')
        p = subprocess.Popen(argv, cwd=ROOT, env=env, stdout=handle, stderr=subprocess.STDOUT, start_new_session=True)
        self.procs.append(p)

    def start_git(self):
        root = self.data/'git'
        repo = root/'demo.git'
        subprocess.run(['git', 'init', '-q', '--bare', '-b', 'main', str(repo)], check=True)
        subprocess.run(['git', '-C', str(repo), 'config', 'http.receivepack', 'true'], check=True)
        seed = self.data/'seed'
        subprocess.run(['git', 'clone', '-q', str(repo), str(seed)], check=True, capture_output=True)
        (seed/'README.md').write_text('# demo\n\nA tiny Python project.\n')
        git = ['git', '-C', str(seed), '-c', 'user.name=seed', '-c', 'user.email=seed@example.com']
        subprocess.run(git+['add', '.'], check=True)
        subprocess.run(git+['commit', '-qm', 'init'], check=True)
        subprocess.run(git+['push', '-q', 'origin', 'HEAD:main'], check=True, capture_output=True)
        self.git_port = free_port()
        handler = type('Handler', (GitHTTP,), {'root': str(root)})
        server = http.server.ThreadingHTTPServer(('0.0.0.0', self.git_port), handler)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.repo_url = f'http://host.docker.internal:{self.git_port}/demo.git'

    def start_platform(self):
        env = {k: v for k, v in os.environ.items() if k in ['PATH', 'HOME', 'LANG', 'LC_ALL', 'TMPDIR', 'TZ', 'DOCKER_HOST']}
        key = secrets.token_hex(32)
        runner = runner_environment(self.data, key, free_port(), env)
        self.pool = runner['GRASP_RUNNER_ID']
        self.launch([str(Path(self.args.gateway).resolve())], {**env, **runner, 'SBGW_DB_PATH': str(self.data/'gateway.db'), 'SBGW_DRIVER': 'docker', 'SBGW_DOCKER_IMAGE': self.args.sandbox_image}, 'gateway')
        port = int(self.base.rsplit(':', 1)[1])
        config = {'server': {'port': port, 'deployment_mode': 'local-demo', 'mcp_advertise': f'http://host.docker.internal:{port}', 'public_advertise': self.base},
                  'database': {'path': str(self.data/'grasp.db')}, 'engine': {'profiles_root': str(self.data/'profiles')},
                  'sandbox': {'runners': [{'id': self.pool, 'api_key': key}], 'runtime_bundle': str(Path(self.args.runtime_bundle).resolve()), 'work_dir': str(self.data/'configs')},
                  'sandbox_backup': {'local_dir': str(self.data/'sandbox-backups')}}
        cfg = self.data/'config.json'
        cfg.write_text(json.dumps(config))
        cfg.chmod(0o600)
        senv = {**env, 'GRASP_BLOBS_ROOT': str(self.data/'blobs'), 'GIT_TERMINAL_PROMPT': '0'}
        self.launch([str(Path(self.args.server).resolve()), str(cfg)], senv, 'server')
        self.wait(lambda: self.req('/api/health').get('ready'), 'server', 90)
        code = subprocess.check_output([str(Path(self.args.server).resolve()), 'setup-code', str(cfg)], cwd=ROOT, env=senv, text=True).strip()
        self.req('/api/auth/setup', {'username': 'admin', 'password': secrets.token_urlsafe(32), 'setupCode': code})

    def req_abs(self, url):
        with urllib.request.urlopen(url, timeout=10) as r:
            return r.status == 200

    def onboard(self):
        cred = self.req('/api/installation/credentials', {'purpose': 'tool_auth', 'toolId': 'deepseek_harness', 'name': 'DeepSeek', 'value': os.environ['DEEPSEEK_API_KEY']})
        cfg = self.req('/api/installation/model-configurations', {'name': 'DeepSeek Flash', 'backend': 'deepseek_harness', 'binding': {'kind': 'platform', 'credentialId': cred['id'], 'modelId': 'deepseek-flash'}, 'state': 'active'})
        git = self.req('/api/installation/credentials', {'purpose': 'git', 'provider': 'gitlab', 'name': 'Local git', 'host': f'http://host.docker.internal:{self.git_port}', 'value': 'local-token'})
        res = self.req('/api/installation/bootstrap-onboarding', {'modelConfigurationId': cfg['id'], 'language': self.lang, 'repoUrl': self.repo_url, 'repoBranch': 'main', 'repoCredentialId': git['id'], 'commitName': 'Grasp E2E', 'commitEmail': 'e2e@example.com'})
        self.conversation_agent = res['conversationAgentId']
        agents = {a['name']: a.get('language', '') for a in self.req('/api/agents')}
        self.report['onboarding'] = {'agents': agents}
        self.log(f'onboarded: agents={agents}')

    def conversation(self):
        project = self.req('/api/projects', {'name': 'Bilingual chat', 'requestId': str(uuid.uuid4())})
        s = self.req('/api/conversations', {'agentName': self.conversation_agent, 'title': 'Conversation',
                                             'projectId': project['id'], 'spaceId': project['defaultSpaceId']})
        if s.get('projectId') != project['id'] or s.get('spaceId') != project['defaultSpaceId']:
            raise AssertionError('Conversation was not bound to its selected project and workspace')
        sid = s['id']
        self.req('/api/conversations/'+sid+'/turns', {'text': self.copy['conversation']})

        def done():
            st = self.req('/api/conversations/'+sid)
            msgs = self.req('/api/conversations/'+sid+'/messages')['messages']
            if st.get('status') == 'error':
                raise RuntimeError('conversation error: '+str(st.get('error')))
            replies = [m for m in msgs if m['role'] == 'assistant']
            if st.get('busy') or not replies:
                return None
            return st, msgs, replies[-1]
        st, msgs, reply = self.wait(done, 'conversation reply', self.args.turn_timeout)
        tools = [json.loads(e) if isinstance(e, str) else e for e in reply.get('events', [])]
        names = sorted({str(((t.get('data') or {}).get('update') or {}).get('title', '')) for t in tools if ((t.get('data') or {}).get('update') or {}).get('sessionUpdate') == 'tool_call'})
        system = [m['content'] for m in msgs if m['role'] == 'system']
        self.report['conversation'] = {'agentLanguage': st.get('agentLanguage'), 'reply': reply.get('content', ''), 'hanShare': han_share(reply.get('content', '')), 'tools': names, 'status': reply.get('status'), 'error': reply.get('error'), 'system': system}
        self.log(f'conversation reply ({han_share(reply.get("content", ""))} Han): {reply.get("content", "")[:300]!r} tools={names}')

        status = reply.get('status')
        if status != 'ok' or reply.get('error'):
            raise AssertionError(f'Conversation reply ended with {status}: {reply.get("error")}')
        if st.get('agentLanguage') != self.lang:
            raise AssertionError(f'Conversation language is {st.get("agentLanguage")}, expected {self.lang}')
        check_language(self.lang, 'Conversation reply', [reply.get('content', '')])

    def stop(self):
        for p in self.procs:
            try:
                os.killpg(p.pid, 15)
            except ProcessLookupError:
                pass
        remove_test_guests(getattr(self,'pool',None))
        (self.out/'report.json').write_text(json.dumps(self.report, ensure_ascii=False, indent=2))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--lang', required=True, choices=list(COPY))
    ap.add_argument('--output', required=True)
    ap.add_argument('--server', required=True)
    ap.add_argument('--gateway', required=True)
    ap.add_argument('--runtime-bundle', required=True)
    ap.add_argument('--sandbox-image', required=True)
    ap.add_argument('--turn-timeout', type=int, default=900)
    args = ap.parse_args()
    run = Run(args)
    try:
        run.start_git()
        run.start_platform()
        run.onboard()
        run.conversation()
    except Exception as e:
        run.report['error'] = str(e)
        run.log(f'error: {e}')
        raise
    finally:
        run.stop()


if __name__ == '__main__':
    main()
