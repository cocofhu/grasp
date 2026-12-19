#!/usr/bin/env python3
"""Real Grasp/gateway/sandbox/MCP E2E with native CLIs and a free model server.

Grasp and the gateway run on this host; agents run in Docker sandboxes built
from agent-e2e-sandbox.Dockerfile. Cursor (a stand-in @cursor/sdk package),
Trae and Kimi Code use explicitly labelled platform wire doubles there. Every
other CLI is the one the product
sandbox image ships. No vendor key is read, inherited or required.
"""
import argparse
import http.cookiejar
import itertools
import json
import os
from pathlib import Path
import secrets
import shlex
import shutil
import signal
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
import urllib.parse
import uuid

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent


def directed_walk(names):
    """Euler walk covers all N*(N-1) ordered switches in N*(N-1)+1 turns."""
    edges = {name: [other for other in names if other != name] for name in names}
    stack, walk = [names[0]], []
    while stack:
        if edges[stack[-1]]:
            stack.append(edges[stack[-1]].pop())
        else:
            walk.append(stack.pop())
    return list(reversed(walk))


def validate_inventory(tools, capabilities):
    ids = [tool['id'] for tool in tools]
    supported = {entry['toolId'] for entry in capabilities}
    if len(set(ids)) != len(ids) or set(ids) != supported:
        raise AssertionError(f'E2E inventory differs from product capabilities: missing={sorted(supported-set(ids))}, extra={sorted(set(ids)-supported)}')
    for tool in tools:
        if tool['mode'] not in ['native-cli', 'platform-wire-fixture', 'platform-sdk-fixture']:
            raise AssertionError(f'unknown E2E coverage mode: {tool["id"]}')
        if tool['mode'] != 'native-cli' and not tool.get('reason'):
            raise AssertionError('a platform double must state the missing native coverage')


def free_port():
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        return sock.getsockname()[1]


def history_tool_completed(message):
    """Require the runtime's parsed native MCP events as well as HTTP evidence."""
    history_calls, completed = set(), set()
    for event in message.get('events', []):
        if isinstance(event, str):
            event = json.loads(event)
        update = (event.get('data') or event.get('params') or {}).get('update') or {}
        if update.get('sessionUpdate') == 'tool_call':
            raw = update.get('rawInput') or {}
            if isinstance(raw, str):
                try:
                    raw = json.loads(raw)
                except ValueError:
                    raw = {}
            name = str(update.get('title', ''))+' '+str(raw.get('toolName', '') if isinstance(raw, dict) else '')
            if 'get_history' in name:
                history_calls.add(update.get('toolCallId'))
        if update.get('sessionUpdate') == 'tool_call_update' and update.get('status') == 'completed':
            completed.add(update.get('toolCallId'))
    return bool(history_calls & completed)


def model_efforts(tool, model):
    return tool.get('modelEfforts', {}).get(model, tool.get('efforts') or [])


def assert_reasoning_requests(requests, effort, backend):
    keys = ['thinking_effort'] if backend == 'kimi_code' else ['reasoning_effort', 'effort', 'output_effort']
    if not requests or any(effort not in [(request.get('reasoning') or {}).get(key) for key in keys] or backend == 'kimi_code' and (request.get('reasoning') or {}).get('thinking_type') != 'enabled' for request in requests):
        raise AssertionError('reasoning strength did not reach every main model request for '+backend+'/'+effort)


def load_codex_fast_report(output):
    # Only bounded diagnostic logs and the result report may be published.
    # Native CLI homes contain private, container-owned state which the
    # unprivileged CI artifact uploader cannot traverse.
    allowed = {'probe.log', 'codex-fast-runtime.log', 'codex-fast-report.json', 'codex-fast-processes.log', 'codex-fast-model-report.json'}
    for artifact in output.iterdir():
        if artifact.name not in allowed or artifact.is_symlink() or not artifact.is_file():
            raise AssertionError('Codex Fast artifacts must contain only report/log files; private CLI state must stay outside the artifact directory')
        with artifact.open('rb') as stream:
            stream.read(1)
    report = json.loads((output/'codex-fast-report.json').read_text())
    if report.get('status') != 'passed' or len(report.get('cases') or []) != 8:
        raise AssertionError('native Codex Fast probe did not complete every required case')
    return report


class E2E:
    def __init__(self, args):
        self.args = args
        self.output = Path(args.output).resolve()
        self.output.mkdir(parents=True, exist_ok=True, mode=0o700)
        self.data = Path(tempfile.mkdtemp(prefix='grasp-agent-e2e-'))
        self.base = f'http://127.0.0.1:{free_port()}'
        self.processes, self.handles, self.sessions, self.cases = [], [], [], []
        self.gateway, self.gateway_key = None, 'agent-e2e-'+secrets.token_hex(12)
        self.client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        self.tools = json.loads((HERE/'agent-e2e-matrix.json').read_text())['tools']
        self.groups = {}
        self.last_messages = []
        self.run = 'switch-'+secrets.token_hex(6)
        self.nonce = 'task-'+secrets.token_hex(12)
        self.marker = 'checkpoint.txt'
        self.fast_probe_report = None

    def request(self, path, body=None, method=None, base=None, headers=None):
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request((base or self.base)+path, data, {'Content-Type': 'application/json', **(headers or {})}, method=method or ('POST' if body is not None else 'GET'))
        try:
            with self.client.open(req, timeout=20) as response:
                raw = response.read(8_000_000)
                return json.loads(raw) if raw else None
        except urllib.error.HTTPError as error:
            # Endpoints and all credentials in this isolated suite are
            # synthetic. Keep the server's stable error code for diagnosis.
            detail = error.read(1500).decode(errors='replace')
            error.msg = str(error.msg)+' '+path+' '+detail
            raise

    def launch(self, argv, env, name):
        handle = (self.output/(name+'.log')).open('w')
        self.handles.append(handle)
        proc = subprocess.Popen(argv, cwd=ROOT, env=env, stdout=handle, stderr=subprocess.STDOUT, start_new_session=True)
        self.processes.append(proc)
        return proc

    def wait(self, condition, label, seconds=60):
        deadline = time.monotonic()+seconds
        while time.monotonic() < deadline:
            for proc in self.processes:
                if proc.poll() is not None:
                    raise AssertionError(f'a managed E2E process exited ({proc.returncode}); see logs')
            try:
                value = condition()
                if value:
                    return value
            except (urllib.error.URLError, ConnectionError, TimeoutError):
                pass
            time.sleep(0.2)
        raise AssertionError(f'timed out waiting for {label}')

    def start(self):
        model_port = free_port()
        self.model = f'http://127.0.0.1:{model_port}'
        # Sandboxes reach this host through the gateway's host-gateway alias.
        self.sandbox_model = f'http://host.docker.internal:{model_port}'
        # Deliberately drop host API keys, login tokens, proxy credentials and
        # CI secrets. The only credentials used below are synthetic localhost data.
        env = {key: value for key, value in os.environ.items() if key in ['PATH', 'HOME', 'LANG', 'LC_ALL', 'TMPDIR', 'TZ', 'DOCKER_HOST']}
        self.launch(['node', str(HERE/'mock-agent-model.mjs'), '--listen', '0.0.0.0', '--port', str(model_port), '--report-file', str(self.output/'model-report.json')], env, 'model')
        self.wait(lambda: self.request('/health', base=self.model), 'mock model')
        self.gateway = f'http://127.0.0.1:{free_port()}'
        gateway_env = {**env, 'SBGW_LISTEN': self.gateway.removeprefix('http://'), 'SBGW_DB_PATH': str(self.data/'gateway.db'), 'SBGW_DRIVER': 'docker', 'SBGW_DOCKER_IMAGE': self.args.sandbox_image, 'SBGW_API_KEYS': self.gateway_key}
        self.launch([str(Path(self.args.gateway).resolve())], gateway_env, 'gateway')
        self.wait(lambda: self.request('/healthz', base=self.gateway) is not None, 'sandbox gateway')
        env.update({'GRASP_BLOBS_ROOT': str(self.data/'blobs'), 'GIT_ASKPASS': '/bin/false', 'GIT_TERMINAL_PROMPT': '0'})
        port = int(self.base.rsplit(':', 1)[1])
        config = {'server': {'port': port, 'deployment_mode': 'local-demo', 'mcp_advertise': f'http://host.docker.internal:{port}', 'public_advertise': self.base}, 'database': {'path': str(self.data/'grasp.db')}, 'engine': {'profiles_root': str(self.data/'profiles')}, 'sandbox': {'gateways': [{'id': 'local', 'url': self.gateway, 'api_key': self.gateway_key, 'transport': 'direct'}], 'runtime_bundle': str(Path(self.args.runtime_bundle).resolve()), 'work_dir': str(self.data/'configs'), 'chat_idle_timeout_seconds': 90}}
        config['sandbox_backup'] = {'local_dir': str(self.data/'sandbox-backups')}
        config_path = self.data/'config.json'
        config_path.write_text(json.dumps(config)); config_path.chmod(0o600)
        self.launch([str(Path(self.args.server).resolve()), str(config_path)], env, 'server')
        self.wait(lambda: self.request('/api/health').get('ready'), 'Grasp readiness')
        code = subprocess.check_output(
            [str(Path(self.args.server).resolve()), 'setup-code', str(config_path)],
            cwd=ROOT, env=env, text=True,
        ).strip()
        self.request('/api/auth/setup', {
            'username': 'e2e-admin', 'password': 'fixture-agent-test-password', 'setupCode': code,
        })
        validate_inventory(self.tools, self.request('/api/installation/tool-capabilities')['items'])
        if self.args.tools:
            wanted = self.args.tools.split(',')
            self.tools = [tool for tool in self.tools if tool['id'] in wanted]
            if {tool['id'] for tool in self.tools} != set(wanted):
                raise AssertionError('unknown --tools selection')

    def seed(self):
        credential = self.request('/api/installation/credentials', {'purpose': 'model_api', 'issuer': 'custom', 'name': 'E2E localhost only', 'secretKind': 'api_key', 'value': 'synthetic-local-model-key'})
        connections = {}
        for protocol in {tool['protocol'] for tool in self.tools if tool['mode'] == 'native-cli'}:
            models = [{'id': model, 'name': model, 'source': 'manual', 'capabilities': {'toolCalls': True, 'reasoning': True}, 'reasoningEfforts': ['low', 'high'], 'contextWindow': 200000, 'maxTokens': 4096} for model in ['gpt-5', 'claude-sonnet-4-6', 'e2e-auxiliary']]
            # OpenCode's documented effort catalog is selected explicitly by
            # provider, never inferred from a model name at a custom endpoint.
            provider = 'openai' if protocol == 'openai-chat-completions' else 'custom'
            connections[protocol] = self.request('/api/installation/model-connections', {'name': 'Local '+protocol, 'providerId': provider, 'protocol': protocol, 'baseUrl': self.sandbox_model+'/v1', 'credentialId': credential['id'], 'auth': {'scheme': 'x-api-key' if protocol == 'anthropic-messages' else 'bearer'}, 'models': models, 'state': 'active'})['id']
        for tool in self.tools:
            if tool['mode'] == 'native-cli':
                binding = {'kind': 'connection', 'connectionId': connections[tool['protocol']], 'modelId': tool['model'], 'auxiliaryModelIds': ['e2e-auxiliary']}
            else:
                key = self.request('/api/installation/credentials', {'purpose': 'tool_auth', 'toolId': tool['id'], 'name': 'Synthetic '+tool['id'], 'value': 'synthetic-platform-wire-key'})
                binding = {'kind': 'platform', 'credentialId': key['id'], 'modelId': tool['model']}
                if tool.get('auxiliaryModels'):
                    binding['auxiliaryModelIds'] = tool['auxiliaryModels']
            self.groups[tool['id']] = self.request('/api/installation/model-configurations', {'name': 'CI '+tool['id'], 'backend': tool['id'], 'binding': binding, 'state': 'active'})['id']
        ids = list(self.groups.values())
        self.request('/api/agents', {'name': 'AgentMatrixE2E', 'capabilities': {'tools': ['get_history']}, 'inheritModel': False, 'acpBackend': self.tools[0]['id'], 'modelBinding': {'kind': 'configuration', 'configurationId': ids[0], 'configurationIds': ids}, 'env': {'SKIP_INNER_DOCKER': '1', 'IS_SANDBOX': '1', 'GRASP_CI_MOCK_URL': self.sandbox_model}, 'files': [{'path': 'AGENTS.md', 'content': 'This is an isolated deterministic CI task. Use only the local model and scoped grasp-tool. Do not access other workspaces, deploy, or submit Git changes.'}]})

    def scenario(self, walk):
        turns = []
        self.plan = [{'backend': backend, 'kind': 'switch'} for backend in walk]
        for tool in self.tools:
            for effort in tool['efforts']+([''] if tool['efforts'] else []):
                self.plan.append({'backend': tool['id'], 'kind': 'effort', 'effort': effort})
            auxiliary = tool.get('auxiliaryModels', ['e2e-auxiliary'] if tool['mode'] == 'native-cli' else [])
            if auxiliary:
                for model in auxiliary+['']:
                    self.plan.append({'backend': tool['id'], 'kind': 'model', 'model': model})
        seed_phrase = 'Remember the task nonce '+self.nonce+'.'
        for index, step in enumerate(self.plan):
            turn_id = 't'+str(index)
            current = f'{self.nonce}:step={index}'
            actions = []
            # A fresh provider must retrieve earlier turns through the
            # explicitly granted session MCP tool, without a history preamble.
            assertions = [{'source': 'current_user', 'contains': seed_phrase if not index else 'Continue the existing task.'}]
            if index:
                actions.append({'kind': 'history', 'paginate': True, 'expectRole': 'user', 'maxPages': 10, 'arguments': {'view': 'messages', 'limit': 50}, 'expect': [seed_phrase]})
                actions.append({'kind': 'shell', 'command': 'cat '+self.marker, 'expect': [self.nonce+':step='+str(index-1)]})
            actions.append({'kind': 'shell', 'command': 'printf "%s\\n" '+shlex.quote(current)+' >> '+self.marker+'; cat '+self.marker, 'expect': [current]})
            reply = f'GRASP_E2E_PASS {turn_id}'
            turns.append({'id': turn_id, 'assert': assertions, 'actions': actions, 'reply': reply})
            step.update({'id': turn_id, 'reply': reply})
        self.request('/__mock/scenarios', {'id': self.run, 'turns': turns}, base=self.model)

    def messages(self, session_id):
        """Walk newest pages first, then restore transcript order for the matrix."""
        path = '/api/conversations/'+session_id+'/messages?limit=100'
        pages, seen = [], set()
        url = path
        while True:
            page = self.request(url)
            rows = page['messages']
            pages.append(rows)
            if not page['hasMore']:
                return list(itertools.chain.from_iterable(reversed(pages)))
            if not rows or rows[0]['id'] in seen:
                raise AssertionError('message cursor did not advance')
            seen.add(rows[0]['id'])
            url = path+'&'+urllib.parse.urlencode({'cursor': rows[0]['id']})

    def completed(self, session_id, expected):
        state = self.request('/api/conversations/'+session_id)
        messages = self.messages(session_id)
        self.last_messages = messages
        if state.get('status') == 'error':
            raise AssertionError(f'Grasp session failed: {state.get("error")}')
        failed = [message for message in messages if message.get('status') == 'failed']
        if failed:
            raise AssertionError(f'turn failed: {failed[-1].get("error")}')
        assistants = [message for message in messages if message['role'] == 'assistant']
        if state.get('busy') or len(assistants) < expected:
            return None
        return state, assistants[-1]

    def resolved_effort(self, step):
        # An empty session effort is stored as the catalog's default level,
        # or else the last advertised one. OpenCode reads the provider
        # catalog, which does not list the matrix auxiliary id, so that model
        # keeps an empty effort.
        effort = step.get('effort') or ''
        if effort:
            return effort
        tool = next(tool for tool in self.tools if tool['id'] == step['backend'])
        model = step.get('model') or tool['model']
        efforts = model_efforts(tool, model)
        if not efforts:
            return ''
        if tool['id'] == 'opencode' and model != tool['model']:
            return ''
        return tool.get('defaultEffort') or efforts[-1]

    def run_matrix(self):
        names = [tool['id'] for tool in self.tools]
        walk = directed_walk(names)
        self.scenario(walk)
        session_id, sandbox_id = None, None
        for index, step in enumerate(self.plan):
            prompt = f'[GRASP_MOCK run={self.run} turn={step["id"]}] Continue the existing task.'
            if index == 0:
                prompt += ' Remember the task nonce '+self.nonce+'.'
                project = self.request('/api/projects', {'name': 'Agent switch matrix', 'requestId': str(uuid.uuid4())})
                session = self.request('/api/conversations', {'projectId': project['id'], 'spaceId': project['defaultSpaceId'], 'agentName': 'AgentMatrixE2E', 'initialConfigurationId': self.groups[step['backend']], 'initialModelId': next(tool['model'] for tool in self.tools if tool['id'] == step['backend']), 'title': 'Credential-free all-agent switch matrix'})
                session_id = session['id']; self.sessions.append(session_id)
            else:
                self.request('/api/conversations/'+session_id+'/model', {'configurationId': self.groups[step['backend']], 'modelId': step.get('model', ''), 'reasoningEffort': step.get('effort', '')})
            self.request('/api/conversations/'+session_id+'/turns', {'text': prompt})
            # The first turn also creates and boots the sandbox.
            timeout = self.args.start_timeout if index == 0 else self.args.turn_timeout
            state, message = self.wait(lambda: self.completed(session_id, index+1), 'turn '+step['id']+' / '+step['backend'], timeout)
            if step['reply'] not in message.get('content', ''):
                raise AssertionError('native CLI reply did not contain the model fixture completion marker')
            if sandbox_id is None:
                sandbox_id = state['sandboxId']
            if state['sandboxId'] != sandbox_id:
                raise AssertionError('switch replaced the sandbox/workspace')
            if state.get('currentConfigurationId') != self.groups[step['backend']]:
                raise AssertionError('actual selected model group differs from the requested group')
            execution = message.get('execution') or {}
            if execution.get('backend') != step['backend'] or execution.get('configurationId') != self.groups[step['backend']]:
                raise AssertionError('persisted reply execution does not match the tool/model group that actually ran')
            expected_model = step.get('model') or next(tool['model'] for tool in self.tools if tool['id'] == step['backend'])
            if execution.get('modelId') != expected_model or execution.get('agentName') != 'AgentMatrixE2E':
                raise AssertionError('reply model or Agent snapshot is not the route that actually ran')
            expected_effort = self.resolved_effort(step)
            if execution.get('reasoningEffort', '') != expected_effort:
                raise AssertionError('persisted reply reasoning does not match this turn: got %r, expected %r' % (execution.get('reasoningEffort', ''), expected_effort))
            if index and not history_tool_completed(message):
                raise AssertionError('native MCP history result did not pass through the runtime event parser')
            case = {'from': self.plan[index-1]['backend'] if index else None, 'to': step['backend'], 'kind': step['kind'], 'effort': step.get('effort'), 'model': step.get('model'), 'mode': next(tool['mode'] for tool in self.tools if tool['id'] == step['backend']), 'sessionId': session_id, 'sandboxId': sandbox_id, 'turn': step['id'], 'status': 'passed', 'execution': execution, 'usage': message.get('usage'), 'durationMs': message.get('durationMs')}
            self.verify_native_usage(step, case, self.request('/__mock/report', base=self.model))
            self.cases.append(case)
            print(json.dumps(case), flush=True)
        pairs = {(case['from'], case['to']) for case in self.cases if case['from'] and case['kind'] == 'switch'}
        if pairs != set(itertools.permutations(names, 2)):
            raise AssertionError('directed switch coverage is incomplete')
        # Reconcile actual native/fixture turn reports with both public token
        # summaries. Switching must neither lose consumption nor ledger it twice.
        parts = ('inputTokens', 'outputTokens', 'cacheReadTokens', 'cacheWriteTokens')
        expected = sum(sum((case.get('usage') or {}).get(part, 0) for part in parts) for case in self.cases)
        platform = self.request('/api/stats/platform-status?timezone=UTC')
        global_stats = self.request('/api/stats/token?window=all&timezone=UTC')
        if platform['cumulativeTokens'] != expected or global_stats['kpi']['total'] != expected:
            raise AssertionError(f'token accounting mismatch: turns={expected}, platform={platform}, global={global_stats["kpi"]}')
        unreported = sum(case.get('usage') is None for case in self.cases)
        if platform['accounting']['incompleteTurns'] < unreported or platform['accounting']['pendingReports']:
            raise AssertionError(f'missing accounting coverage: unreported={unreported}, accounting={platform["accounting"]}')
        report = self.request('/__mock/report', base=self.model)
        for step in self.plan:
            observed = [request for request in report['requests'] if request.get('run') == self.run and request.get('turn') == step['id']]
            self.verify_native_usage(step, next(case for case in self.cases if case['turn'] == step['id']), report)
            if not any(request.get('completed') for request in observed):
                raise AssertionError('missing real native model request completion evidence for '+step['id'])
            model = step.get('model') or next(tool['model'] for tool in self.tools if tool['id'] == step['backend'])
            if not any(request.get('model') == model and request.get('completed') for request in observed):
                raise AssertionError('selected primary/auxiliary model did not reach the upstream API for '+step['id'])
            main_requests = [request for request in observed if request.get('availableTools') and not request.get('failure') and request.get('model') == model]
            if step['backend'] != 'codex' and any(request.get('serviceTier') in ['priority', 'fast'] for request in observed):
                raise AssertionError('Codex Fast mode leaked into another backend: '+step['backend'])
            wired = step.get('effort') or (self.resolved_effort(step) if step['backend'] == 'kimi_code' or step['kind'] == 'effort' and step.get('effort') == '' else '')
            if wired:
                assert_reasoning_requests(main_requests, wired, step['backend'])
            elif step['backend'] == 'kimi_code' and any(any(key in (request.get('reasoning') or {}) for key in ['thinking_effort', 'reasoning_effort', 'effort', 'output_effort']) for request in main_requests):
                raise AssertionError('unsupported Kimi model received a reasoning strength')
        self.check_efforts(session_id)
        persisted = [message for message in self.messages(session_id) if message['role'] == 'assistant']
        if len(persisted) != len(self.plan):
            raise AssertionError('assistant replies were dropped or duplicated')
        for message, step in zip(persisted, self.plan):
            execution = message.get('execution') or {}
            if execution.get('backend') != step['backend'] or execution.get('configurationId') != self.groups[step['backend']]:
                raise AssertionError('later selection changed an earlier reply execution snapshot')
            expected_model = step.get('model') or next(tool['model'] for tool in self.tools if tool['id'] == step['backend'])
            if execution.get('modelId') != expected_model or execution.get('agentName') != 'AgentMatrixE2E' or execution.get('reasoningEffort', '') != self.resolved_effort(step):
                raise AssertionError('later selection relabelled an earlier reply model/Agent/effort')

    def check_efforts(self, session_id):
        # Unsupported strengths must be rejected, not silently reported applied.
        for tool in self.tools:
            models = ['']+(tool.get('auxiliaryModels', []) if tool.get('modelEfforts') else [])
            for model in models:
                state = self.request('/api/conversations/'+session_id+'/model', {'configurationId': self.groups[tool['id']], 'modelId': model})
                available = state.get('reasoningEfforts') or []
                expected = model_efforts(tool, model or tool['model'])
                if expected:
                    if not set(expected).issubset(available):
                        raise AssertionError('declared reasoning levels missing for '+tool['id'])
                    unsupported = tool.get('unsupportedEfforts', [])
                else:
                    if available:
                        raise AssertionError('unsupported reasoning unexpectedly exposed for '+tool['id'])
                    unsupported = ['high']
                for effort in unsupported:
                    try:
                        self.request('/api/conversations/'+session_id+'/model', {'reasoningEffort': effort})
                    except urllib.error.HTTPError as error:
                        if error.code != 400:
                            raise
                    else:
                        raise AssertionError('unsupported reasoning strength was silently accepted for '+tool['id']+'/'+effort)

    def check_codex_fast_mode(self):
        # Public Fast selection is limited to official platform model metadata.
        # A separate real runtime/CLI probe declares that capability explicitly
        # while keeping every model request inside its container-local fixture.
        if not any(tool['id'] == 'codex' for tool in self.tools):
            return
        output = self.output/'codex-fast-mode'
        output.mkdir(mode=0o700, exist_ok=True)
        container = 'grasp-codex-fast-probe-'+secrets.token_hex(6)
        argv = ['docker', 'run', '--rm', '--name', container,
                '-v', str(HERE)+':/probe-scripts:ro',
                '-v', str(Path(self.args.runtime_bundle).resolve())+':/probe-runtime.tgz:ro',
                '-v', str(output)+':/probe-output',
                '--entrypoint', '/bin/bash', self.args.sandbox_image, '-lc',
                'mkdir -p /probe-runtime && tar -xzf /probe-runtime.tgz -C /probe-runtime && exec node /probe-scripts/codex-fast-mode-probe.mjs /probe-runtime /probe-output']
        try:
            with (output/'probe.log').open('w') as log:
                subprocess.run(argv, cwd=ROOT, stdout=log, stderr=subprocess.STDOUT, check=True, timeout=240)
            self.fast_probe_report = load_codex_fast_report(output)
        finally:
            subprocess.run(['docker', 'rm', '-f', container], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False)

    def verify_native_usage(self, step, case, report):
        tool = next(tool for tool in self.tools if tool['id'] == step['backend'])
        if tool['mode'] != 'native-cli':
            return
        parts = ('inputTokens', 'outputTokens', 'cacheReadTokens', 'cacheWriteTokens')
        observed = [request for request in report['requests'] if request.get('run') == self.run and request.get('turn') == step['id']]
        upstream = {part: sum(request.get('usage', {}).get(part, 0) for request in observed) for part in parts}
        recorded = {part: (case.get('usage') or {}).get(part, 0) for part in parts}
        if recorded != upstream:
            raise AssertionError(f'native token accounting mismatch for {step["backend"]}/{step["id"]}: upstream={upstream}, recorded={recorded}')

    def save_report(self, error=None):
        report = {'status': 'failed' if error else 'passed', 'error': str(error) if error else None, 'fullInventory': not bool(self.args.tools), 'tools': self.tools, 'switches': self.cases, 'paidModelCalls': 0, 'nativePlatformInference': 'not covered: Cursor, Trae and Kimi Code require their own platform credentials; their CLI and SDK wire adapters are exercised with labelled doubles'}
        report['codexFastMode'] = self.fast_probe_report
        (self.output/'report.json').write_text(json.dumps(report, indent=2))
        if error:
            # Test prompts, commands and credentials are synthetic. Keep the
            # failing CLI's native event evidence, never its environment/config.
            (self.output/'failure-messages.json').write_text(json.dumps(self.last_messages[-4:], indent=2))

    def close(self):
        errors = []
        for session in self.sessions:
            try:
                result = self.request('/api/conversations/'+session+'/close', {})
                if result.get('status') != 'closed':
                    errors.append('session did not close: '+session)
            except Exception as error:
                errors.append('session cleanup failed: '+str(error))
        if self.gateway:
            # Never leave a sandbox container behind, even when Grasp failed
            # before it could release one.
            auth = {'Authorization': 'Bearer '+self.gateway_key}
            try:
                for sandbox in (self.request('/api/v1/sandboxes', base=self.gateway, headers=auth) or {}).get('sandboxes') or []:
                    self.request('/api/v1/sandboxes/'+sandbox['id'], method='DELETE', base=self.gateway, headers=auth)
            except Exception as error:
                errors.append('sandbox cleanup failed: '+str(error))
        for proc in reversed(self.processes):
            if proc.poll() is None:
                try:
                    os.killpg(proc.pid, signal.SIGTERM)
                except ProcessLookupError:
                    continue
                try:
                    proc.wait(timeout=8)
                except subprocess.TimeoutExpired:
                    try:
                        os.killpg(proc.pid, signal.SIGKILL)
                    except ProcessLookupError:
                        pass
                    proc.wait()
        for handle in self.handles:
            handle.close()
        if not self.args.keep_data:
            shutil.rmtree(self.data)
        if errors:
            raise AssertionError('; '.join(errors))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--server', required=True, help='built Grasp server executable')
    parser.add_argument('--gateway', required=True, help='built sandbox-gateway executable')
    parser.add_argument('--runtime-bundle', required=True, help='sandbox-runtime.tgz built by scripts/build-sandbox-runtime.sh')
    parser.add_argument('--sandbox-image', required=True, help='image built from agent-e2e-sandbox.Dockerfile')
    parser.add_argument('--output', default='agent-e2e-artifacts')
    parser.add_argument('--tools', help='local debugging subset only; CI always uses all tools')
    parser.add_argument('--start-timeout', type=int, default=900, help='first turn, including sandbox creation')
    parser.add_argument('--turn-timeout', type=int, default=120)
    parser.add_argument('--keep-data', action='store_true')
    args = parser.parse_args()
    test = E2E(args)
    failure = None
    try:
        test.start(); test.seed(); test.run_matrix(); test.check_codex_fast_mode()
    except Exception as error:
        failure = error
    finally:
        try:
            test.close()
        except Exception as error:
            failure = AssertionError(str(failure)+'; '+str(error)) if failure else error
        test.save_report(failure)
    if failure:
        raise failure


if __name__ == '__main__':
    main()
