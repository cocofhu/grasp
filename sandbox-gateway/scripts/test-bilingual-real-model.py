#!/usr/bin/env python3
"""Real-model bilingual regression: one language per process.

Starts a real Grasp server, sandbox gateway and Docker sandboxes built from
this checkout, onboards in the given language with DeepSeek Harness, then runs
one Solo session and the default workflow end to end, answering the clarify
Agent like a user would. Writes report.json with every reply, node output and
artifact and its share of Chinese characters. Enabled scenarios fail on an
incomplete run or a language mismatch; report.json is retained on failure.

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
import tempfile
import threading
import time
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent.parent
HAN = re.compile(r'[\u4e00-\u9fff]')
WORD = re.compile(r'[A-Za-z\u4e00-\u9fff]')

COPY = {
    'zh-CN': {
        'solo': '请先用 get_history 工具看一下本会话历史，然后用两句话告诉我：你是谁，以及你能帮我做什么。',
        'feature': '在仓库根目录新增 hello.py：运行时打印 "Hello, Grasp"；再新增 test_hello.py，用 unittest 校验输出。',
        'answer': '按你推荐的方案来，保持最小实现，不需要额外功能。',
        'confirm': '需求和计划我都确认了，请继续流转到实现。',
    },
    'en': {
        'solo': 'First use the get_history tool to look at this session, then tell me in two sentences who you are and what you can help me with.',
        'feature': 'Add hello.py at the repository root that prints "Hello, Grasp" when run, and test_hello.py that checks the output with unittest.',
        'answer': 'Go with your recommended option and keep it minimal; no extra features.',
        'confirm': 'I confirm the requirement and the plan. Please move on to implementation.',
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
        self.repo = repo
        self.seed_commit = subprocess.check_output(['git', '-C', str(repo), 'rev-parse', 'HEAD'], text=True).strip()

    def start_platform(self):
        env = {k: v for k, v in os.environ.items() if k in ['PATH', 'HOME', 'LANG', 'LC_ALL', 'TMPDIR', 'TZ', 'DOCKER_HOST']}
        gw = f'http://127.0.0.1:{free_port()}'
        key = 'bilingual-'+secrets.token_hex(8)
        self.launch([str(Path(self.args.gateway).resolve())], {**env, 'SBGW_LISTEN': gw.removeprefix('http://'), 'SBGW_DB_PATH': str(self.data/'gateway.db'), 'SBGW_DRIVER': 'docker', 'SBGW_DOCKER_IMAGE': self.args.sandbox_image, 'SBGW_API_KEYS': key}, 'gateway')
        self.wait(lambda: self.req_abs(gw+'/healthz'), 'gateway', 60)
        port = int(self.base.rsplit(':', 1)[1])
        config = {'server': {'port': port, 'deployment_mode': 'local-demo', 'mcp_advertise': f'http://host.docker.internal:{port}', 'public_advertise': self.base},
                  'database': {'path': str(self.data/'grasp.db')}, 'engine': {'profiles_root': str(self.data/'profiles')},
                  'sandbox': {'gateway_url': gw, 'gateway_api_key': key, 'runtime_bundle': str(Path(self.args.runtime_bundle).resolve()), 'work_dir': str(self.data/'configs')},
                  'solo_backup': {'local_dir': str(self.data/'solo-backups')}}
        cfg = self.data/'config.json'
        cfg.write_text(json.dumps(config))
        cfg.chmod(0o600)
        senv = {**env, 'GRASP_BLOBS_ROOT': str(self.data/'blobs'), 'GIT_TERMINAL_PROMPT': '0'}
        self.launch([str(Path(self.args.server).resolve()), str(cfg)], senv, 'server')
        self.wait(lambda: self.req('/api/health').get('ready'), 'server', 90)
        code = subprocess.check_output([str(Path(self.args.server).resolve()), 'setup-code', str(cfg)], cwd=ROOT, env=senv, text=True).strip()
        self.req('/api/auth/setup', {'username': 'admin', 'password': secrets.token_urlsafe(32), 'setup_code': code})

    def req_abs(self, url):
        with urllib.request.urlopen(url, timeout=10) as r:
            return r.status == 200

    def onboard(self):
        cred = self.req('/api/workspace/credentials', {'purpose': 'tool_auth', 'toolId': 'deepseek_harness', 'name': 'DeepSeek', 'value': os.environ['DEEPSEEK_API_KEY']})
        cfg = self.req('/api/workspace/model-configurations', {'name': 'DeepSeek Flash', 'backend': 'deepseek_harness', 'binding': {'kind': 'platform', 'credentialId': cred['id'], 'modelId': 'deepseek-flash'}, 'state': 'active'})
        git = self.req('/api/workspace/credentials', {'purpose': 'git', 'provider': 'gitlab', 'name': 'Local git', 'host': f'http://host.docker.internal:{self.git_port}', 'value': 'local-token'})
        res = self.req('/api/workspace/bootstrap-onboarding', {'modelConfigurationId': cfg['id'], 'language': self.lang, 'repoUrl': self.repo_url, 'repoBranch': 'main', 'repoCredentialId': git['id'], 'commitName': 'Grasp E2E', 'commitEmail': 'e2e@example.com'})
        self.workflow_id, self.solo_agent = res['workflowId'], res['soloAgentId']
        agents = {a['name']: a.get('language', '') for a in self.req('/api/agents')}
        wf = self.req('/api/workflows/'+self.workflow_id)
        self.report['onboarding'] = {'agents': agents, 'workflow': wf.get('name'), 'prompts': {n['id']: n.get('config', {}).get('prompt', '') for n in wf.get('nodes', wf.get('graph', {}).get('nodes', [])) if n.get('type') == 'agent'}}
        self.log(f'onboarded: agents={agents} workflow={wf.get("name")}')

    def solo(self):
        s = self.req('/api/solo/sessions', {'agentName': self.solo_agent, 'text': self.copy['solo'], 'title': 'Solo session'})
        sid = s['id']

        def done():
            st = self.req('/api/solo/sessions/'+sid)
            msgs = self.req('/api/solo/sessions/'+sid+'/messages')
            if st.get('status') == 'error':
                raise RuntimeError('solo session error: '+str(st.get('error')))
            replies = [m for m in msgs if m['role'] == 'assistant']
            if st.get('busy') or not replies:
                return None
            return st, msgs, replies[-1]
        st, msgs, reply = self.wait(done, 'solo reply', self.args.turn_timeout)
        tools = [json.loads(e) if isinstance(e, str) else e for e in reply.get('events', [])]
        names = sorted({str(((t.get('data') or {}).get('update') or {}).get('title', '')) for t in tools if ((t.get('data') or {}).get('update') or {}).get('sessionUpdate') == 'tool_call'})
        system = [m['content'] for m in msgs if m['role'] == 'system']
        self.report['solo'] = {'agentLanguage': st.get('agentLanguage'), 'reply': reply.get('content', ''), 'hanShare': han_share(reply.get('content', '')), 'tools': names, 'status': reply.get('status'), 'error': reply.get('error'), 'system': system}
        self.log(f'solo reply ({han_share(reply.get("content", ""))} Han): {reply.get("content", "")[:300]!r} tools={names}')

        status = reply.get('status')
        if status != 'ok' or reply.get('error'):
            raise AssertionError(f'Solo reply ended with {status}: {reply.get("error")}')
        if st.get('agentLanguage') != self.lang:
            raise AssertionError(f'Solo language is {st.get("agentLanguage")}, expected {self.lang}')
        check_language(self.lang, 'Solo reply', [reply.get('content', '')])

    def clarify_dialogue(self, run):
        session = run.get('workflowSession') or {}
        sid = session.get('id')
        turns = (session.get('transcript') or {}).get('turns')
        if not sid or turns is None:
            raise AssertionError('missing workflow session or turn attribution')
        rows = []
        for msg in self.req(f'/api/solo/sessions/{sid}/messages') or []:
            role = msg.get('role')
            if role not in ('user', 'assistant'):
                continue
            turn = msg.get('id') if role == 'user' else msg.get('turnId')
            scope = turns.get(turn) or {}
            if scope.get('nodeId') != 'clarify' or (role == 'user' and scope.get('control')):
                continue
            if role == 'assistant' and (msg.get('status') != 'ok' or msg.get('error')):
                raise AssertionError(f'clarify reply ended with {msg.get("status")}: {msg.get("error")}')
            rows.append({'role': 'agent' if role == 'assistant' else role, 'text': msg.get('content') or ''})
        return rows

    def workflow(self):
        run = self.req(f'/api/workflows/{self.workflow_id}/runs', {'inputs': {'feature': self.copy['feature']}, 'trigger': 'manual'})
        rid = run['id']
        self.report['runId'] = rid
        answered, agent_turns, passed = 0, 0, False
        deadline = time.monotonic()+self.args.run_timeout
        seen = {}
        r = run
        while time.monotonic() < deadline:
            r = self.req('/api/runs/'+rid)
            status = r.get('status')
            nodes = {k: v.get('status') for k, v in (r.get('nodeRuns') or {}).items()}
            if nodes != seen:
                self.log(f'run {status}: {nodes}')
                seen = nodes
            if status in ('completed', 'failed', 'cancelled'):
                break
            if not passed and status == 'waiting_human' and nodes.get('clarify') == 'waiting_human':
                rows = self.clarify_dialogue(r)
                finished = [row for row in rows if row['role'] == 'agent']
                if not rows and answered == 0:
                    self.req(f'/api/runs/{rid}/nodes/clarify/reply', {'text': self.copy['feature']})
                    answered = 1
                    self.log('sent the opening message')
                elif len(finished) > agent_turns:
                    agent_turns = len(finished)
                    names = {a.get('name') for a in self.req(f'/api/runs/{rid}/artifacts') or []}
                    schemas = {str(n).removesuffix('.json') for n in names}
                    if {'clarified_requirement', 'plan'} <= schemas or answered > self.args.clarify_rounds:
                        self.req(f'/api/runs/{rid}/nodes/clarify/reply', {'text': '', 'force': True})
                        passed = True
                        self.log(f'confirmed and advanced clarify (artifacts: {sorted(n for n in names if n)})')
                    else:
                        self.req(f'/api/runs/{rid}/nodes/clarify/reply', {'text': self.copy['answer']})
                        answered += 1
                        self.log(f'answered clarify #{answered}')
            time.sleep(10)
        else:
            self.report['run'] = {'status': r.get('status'), 'nodes': seen}
            raise TimeoutError(f'workflow {rid} timed out in {r.get("status")}')
        self.collect(rid, r)

    def collect(self, rid, r):
        self.report['run'] = {'status': r.get('status'), 'error': r.get('failureReason') or r.get('error'), 'nodes': {}}
        for nid, nr in (r.get('nodeRuns') or {}).items():
            out = nr.get('outputMd') or ''
            self.report['run']['nodes'][nid] = {'status': nr.get('status'), 'error': nr.get('error'), 'output': out, 'outputHan': han_share(out),
                                                'mcp': [c.get('tool') for c in nr.get('mcpCalls') or []]}
        if r.get('status') != 'completed':
            raise AssertionError(f'workflow ended with {r.get("status")}: {self.report["run"]["error"]}')
        rows = self.clarify_dialogue(r)
        self.report['clarifyDialogue'] = [dict(row, han=han_share(row['text'])) for row in rows]
        arts = self.report['artifacts'] = []
        for a in self.req(f'/api/runs/{rid}/artifacts') or []:
            content = self.req(f'/api/artifacts/{a["id"]}/content')['content']
            arts.append({'name': a.get('name'), 'node': a.get('nodeId'), 'han': han_share(content), 'content': content})
        git_log = ['git', '-C', str(self.repo), 'log', '--all']
        self.report['gitLog'] = subprocess.check_output(git_log + ['--format=%h %s'], text=True).strip().splitlines()
        messages = subprocess.check_output(git_log + ['^'+self.seed_commit, '--format=%B'], text=True)

        check_language(self.lang, 'clarify Agent replies', [row['text'] for row in rows if row['role'] == 'agent'])
        agent_nodes = self.report['onboarding']['prompts']
        nodes = self.report['run']['nodes']
        check_language(self.lang, 'Agent node outputs', [nodes[nid]['output'] for nid in agent_nodes if nid in nodes])
        check_language(self.lang, 'artifacts', [a['content'] for a in arts])
        check_language(self.lang, 'new commit messages', [messages])

    def scenarios(self):
        failures = []
        for name, skip, execute in [('solo', self.args.skip_solo, self.solo), ('workflow', self.args.skip_workflow, self.workflow)]:
            if skip:
                continue
            try:
                execute()
            except Exception as e:  # A failed Solo still leaves the workflow runnable.
                self.report[name+'Error'] = str(e)
                failures.append(f'{name}: {e}')
                self.log(f'{name} failed: {e}')
        if failures:
            raise RuntimeError('; '.join(failures))

    def stop(self):
        for p in self.procs:
            try:
                os.killpg(p.pid, 15)
            except ProcessLookupError:
                pass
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
    ap.add_argument('--run-timeout', type=int, default=5400)
    ap.add_argument('--clarify-rounds', type=int, default=2)
    ap.add_argument('--skip-solo', action='store_true')
    ap.add_argument('--skip-workflow', action='store_true')
    args = ap.parse_args()
    if args.skip_solo and args.skip_workflow:
        ap.error('enable Solo or the workflow')
    run = Run(args)
    try:
        run.start_git()
        run.start_platform()
        run.onboard()
        run.scenarios()
    except Exception as e:
        run.report['error'] = str(e)
        run.log(f'error: {e}')
        raise
    finally:
        run.stop()


if __name__ == '__main__':
    main()
