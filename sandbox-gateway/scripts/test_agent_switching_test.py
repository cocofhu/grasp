"""Contracts which prevent accidental gaps in the integration matrix."""
import importlib.util
import itertools
import json
from pathlib import Path
import unittest
import uuid
from unittest.mock import Mock, patch
from types import SimpleNamespace
import tempfile

spec = importlib.util.spec_from_file_location('agent_switching', Path(__file__).with_name('test-agent-switching.py'))
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)


class MatrixContracts(unittest.TestCase):
    def test_matrix_uses_private_server_redis_for_server_and_setup(self):
        test = runner.E2E.__new__(runner.E2E)
        test.base, test.pool_key, test.tools = 'http://127.0.0.1:1234', 'test', []
        test.args = SimpleNamespace(server='server', gateway='gateway', runtime_bundle='bundle', sandbox_image='image', tools='')
        test.launch, test.wait, test.request = Mock(), Mock(), Mock(return_value={'items': []})
        db = SimpleNamespace(server_redis='redis://server/0', gateway={'SBGW_REDIS_URL': 'redis://gateway/0'})
        pool = {'SBGW_POOL_ID': 'ci', 'SBGW_CONTROL_ADDR': '127.0.0.1:18090', 'SBGW_API_KEYS': 'synthetic'}
        with tempfile.TemporaryDirectory() as directory, \
                patch.object(runner, 'gateway_environment', return_value=pool), \
                patch.object(runner, 'wait_gateway'), patch.object(runner, 'validate_inventory'), \
                patch.object(runner, 'provision_postgres', return_value=db), \
                patch.object(runner, 'provision_storage'), \
                patch.object(runner.subprocess, 'check_output', return_value='code') as setup:
            test.data = test.output = Path(directory)
            test.start()
        envs = {call.args[2]: call.args[1] for call in test.launch.call_args_list}
        self.assertEqual(envs['server']['GRASP_REDIS_URL'], db.server_redis)
        self.assertEqual(setup.call_args.kwargs['env']['GRASP_REDIS_URL'], db.server_redis)
        self.assertNotIn('GRASP_REDIS_URL', envs['gateway'])
        self.assertEqual(envs['gateway']['SBGW_REDIS_URL'], 'redis://gateway/0')

    def test_matrix_follows_message_pages_in_chronological_order(self):
        test = runner.E2E.__new__(runner.E2E)
        test.request = Mock(side_effect=[
            {'messages': [{'id': 'reply:2'}, {'id': '3'}], 'hasMore': True},
            {'messages': [{'id': '1'}], 'hasMore': False},
        ])
        self.assertEqual([row['id'] for row in test.messages('chat')], ['1', 'reply:2', '3'])
        test.request.assert_called_with('/api/conversations/chat/messages?limit=100&cursor=reply%3A2')

    def test_matrix_rejects_a_stalled_message_cursor(self):
        test = runner.E2E.__new__(runner.E2E)
        test.request = Mock(return_value={'messages': [{'id': '1'}], 'hasMore': True})
        with self.assertRaisesRegex(AssertionError, 'cursor did not advance'):
            test.messages('chat')

    def test_every_directed_pair_is_exercised_once(self):
        names = ['cursor', 'claude_code', 'codebuddy', 'trae', 'opencode', 'codex', 'deepseek_harness', 'kimi_code']
        walk = runner.directed_walk(names)
        edges = list(zip(walk, walk[1:]))
        self.assertEqual(len(walk), 57)
        self.assertEqual(len(set(edges)), 56)
        self.assertEqual(set(edges), set(itertools.permutations(names, 2)))

    def test_first_prompt_is_a_turn_and_later_history_is_requested(self):
        tools = json.loads(Path(__file__).with_name('agent-e2e-matrix.json').read_text())['tools']
        test = runner.E2E.__new__(runner.E2E)
        test.tools = [tool for tool in tools if tool['id'] == 'cursor']
        test.nonce, test.marker, test.run, test.model = 'task-matrix', 'checkpoint.txt', 'unit-test', 'http://localhost'
        test.args, test.sessions, test.groups = SimpleNamespace(start_timeout=5), [], {'cursor': 'choice'}
        test.request = Mock(side_effect=[
            None,
            {'id': 'project', 'defaultSpaceId': 'space'},
            {'id': 'chat'},
            None,
        ])
        test.wait = Mock(side_effect=StopIteration)
        with self.assertRaises(StopIteration):
            test.run_matrix()
        scenario, project, created, submitted = test.request.call_args_list
        self.assertEqual(project.args[0], '/api/projects')
        self.assertTrue(project.args[1]['name'])
        self.assertEqual(uuid.UUID(project.args[1]['requestId']).version, 4)
        self.assertEqual(created.args[0], '/api/conversations')
        self.assertEqual(created.args[1]['projectId'], 'project')
        self.assertEqual(created.args[1]['spaceId'], 'space')
        self.assertNotIn('text', created.args[1])
        self.assertEqual(submitted.args[0], '/api/conversations/chat/turns')
        self.assertIn(test.nonce, submitted.args[1]['text'])
        self.assertEqual(uuid.UUID(submitted.args[1]['clientMessageId']).version, 4)
        history = scenario.args[1]['turns'][1]['actions'][0]
        self.assertEqual(history['kind'], 'history')
        self.assertIn(test.nonce, history['expect'][0])

    def test_new_product_agent_without_case_fails(self):
        tools = [{'id': 'opencode', 'mode': 'native-cli'}]
        with self.assertRaisesRegex(AssertionError, 'missing=.*new_agent'):
            runner.validate_inventory(tools, [{'toolId': 'opencode'}, {'toolId': 'new_agent'}])

    def test_removed_product_agent_cannot_leave_stale_green_case(self):
        tools = [{'id': 'opencode', 'mode': 'native-cli'}]
        with self.assertRaisesRegex(AssertionError, 'extra=.*opencode'):
            runner.validate_inventory(tools, [])

    def test_platform_wire_coverage_must_be_explicit(self):
        for mode in ['platform-wire-fixture', 'platform-sdk-fixture']:
            with self.assertRaisesRegex(AssertionError, 'missing native coverage'):
                runner.validate_inventory([{'id': 'cursor', 'mode': mode}], [{'toolId': 'cursor'}])

    def test_cursor_matrix_runs_the_sdk_with_its_default_effort(self):
        tools = json.loads(Path(__file__).with_name('agent-e2e-matrix.json').read_text())['tools']
        tool = next(tool for tool in tools if tool['id'] == 'cursor')
        self.assertEqual((tool['mode'], tool['sdk']), ('platform-sdk-fixture', '/opt/grasp/cursor-sdk'))
        self.assertIn('vendor inference is not covered', tool['reason'])
        test = runner.E2E.__new__(runner.E2E)
        test.tools, test.nonce, test.marker, test.run, test.model = [tool], 'task-'+'a'*24, 'checkpoint.txt', 'unit-test', 'http://localhost'
        test.request = lambda *_args, **_kwargs: None
        test.scenario(['cursor'])
        self.assertEqual([step.get('effort') for step in test.plan if step['kind'] == 'effort'], ['low', 'high', ''])
        self.assertEqual([test.resolved_effort(step) for step in test.plan], ['medium', 'low', 'high', 'medium'])
        self.assertFalse([step for step in test.plan if step['kind'] == 'model'])

    def test_kimi_matrix_covers_efforts_reset_and_supported_and_unsupported_auxiliary_models(self):
        tools = json.loads(Path(__file__).with_name('agent-e2e-matrix.json').read_text())['tools']
        tool = next(tool for tool in tools if tool['id'] == 'kimi_code')
        self.assertEqual(tool['mode'], 'platform-wire-fixture')
        self.assertIn('vendor inference is not covered', tool['reason'])
        self.assertEqual(tool['model'], 'k3.1-pro')
        self.assertEqual(tool['efforts'], ['low', 'high', 'max'])
        test = runner.E2E.__new__(runner.E2E)
        test.tools, test.nonce, test.marker, test.run, test.model = [tool], 'task-'+'a'*24, 'checkpoint.txt', 'unit-test', 'http://localhost'
        test.request = lambda *_args, **_kwargs: None
        test.scenario(['kimi_code'])
        self.assertEqual([step.get('effort') for step in test.plan if step['kind'] == 'effort'], ['low', 'high', 'max', ''])
        self.assertEqual([test.resolved_effort(step) for step in test.plan], ['max', 'low', 'high', 'max', 'max', 'max', 'max', '', 'max'])
        self.assertEqual([step.get('model') for step in test.plan if step['kind'] == 'model'], ['k3', 'kimi-for-coding', 'kimi-for-coding-highspeed', ''])

    def test_reasoning_wire_assertion_requires_every_request_to_carry_the_selected_level(self):
        for requests in [[], [{'reasoning': {}}], [{'reasoning': {'reasoning_effort': 'max'}}], [{'reasoning': {'thinking_effort': 'max'}}], [{'reasoning': {'thinking_type': 'enabled', 'thinking_effort': 'low'}}], [{'reasoning': {'thinking_type': 'enabled', 'thinking_effort': 'max'}}, {'reasoning': {'thinking_type': 'enabled', 'thinking_effort': 'high'}}]]:
            with self.assertRaisesRegex(AssertionError, 'every main model request'):
                runner.assert_reasoning_requests(requests, 'max', 'kimi_code')
        runner.assert_reasoning_requests([{'reasoning': {'thinking_type': 'enabled', 'thinking_effort': 'max'}}, {'reasoning': {'thinking_type': 'enabled', 'thinking_effort': 'max'}}], 'max', 'kimi_code')

    def test_fast_probe_artifacts_exclude_private_cli_state(self):
        with tempfile.TemporaryDirectory() as data:
            output = Path(data)
            report = {'status': 'passed', 'cases': [{} for _ in range(8)]}
            (output/'codex-fast-report.json').write_text(json.dumps(report))
            (output/'probe.log').write_text('native probe completed\n')
            (output/'codex-fast-runtime.log').write_text('runtime completed\n')
            (output/'codex-fast-processes.log').write_text('after runtime stop: none\n')
            self.assertEqual(runner.load_codex_fast_report(output), report)
            private = output/'codex-home'/'tmp'/'arg0-linux'
            private.mkdir(parents=True, mode=0o700)
            with self.assertRaisesRegex(AssertionError, 'private CLI state'):
                runner.load_codex_fast_report(output)

    def test_fast_probe_rejects_symlinks_and_incomplete_native_coverage(self):
        with tempfile.TemporaryDirectory() as data:
            output = Path(data)
            report = output/'codex-fast-report.json'
            report.write_text(json.dumps({'status': 'passed', 'cases': [{} for _ in range(7)]}))
            with self.assertRaisesRegex(AssertionError, 'every required case'):
                runner.load_codex_fast_report(output)
            report.write_text(json.dumps({'status': 'passed', 'cases': [{} for _ in range(8)]}))
            (output/'probe.log').symlink_to(report)
            with self.assertRaisesRegex(AssertionError, 'only report/log files'):
                runner.load_codex_fast_report(output)

    def test_history_result_must_match_its_native_call(self):
        message = {'events': [
            {'data': {'update': {'sessionUpdate': 'tool_call', 'toolCallId': 'history-1', 'title': 'grasp-tool/get_history'}}},
            {'data': {'update': {'sessionUpdate': 'tool_call_update', 'toolCallId': 'other', 'status': 'completed'}}},
        ]}
        self.assertFalse(runner.history_tool_completed(message))
        message['events'].append({'data': {'update': {'sessionUpdate': 'tool_call_update', 'toolCallId': 'history-1', 'status': 'completed'}}})
        self.assertTrue(runner.history_tool_completed(message))

    def test_deferred_native_history_is_distinguished_from_discovery(self):
        message = {'events': [
            {'data': {'update': {'sessionUpdate': 'tool_call', 'toolCallId': 'search', 'title': 'ToolSearch', 'rawInput': {'query': 'get_history'}}}},
            {'data': {'update': {'sessionUpdate': 'tool_call_update', 'toolCallId': 'search', 'status': 'completed'}}},
        ]}
        self.assertFalse(runner.history_tool_completed(message))
        message['events'].extend([
            {'data': {'update': {'sessionUpdate': 'tool_call', 'toolCallId': 'actual', 'title': 'DeferExecuteTool', 'rawInput': {'toolName': 'mcp__grasp-tool__get_history'}}}},
            {'data': {'update': {'sessionUpdate': 'tool_call_update', 'toolCallId': 'actual', 'status': 'completed'}}},
        ])
        self.assertTrue(runner.history_tool_completed(message))

    def test_failed_session_cleanup_cannot_be_reported_as_success(self):
        with tempfile.TemporaryDirectory() as data:
            test = runner.E2E.__new__(runner.E2E)
            test.sessions, test.processes, test.handles = ['test-session'], [], []
            test.args, test.data, test.pool = SimpleNamespace(keep_data=True), Path(data), None
            def rejected(*_args, **_kwargs):
                raise ConnectionError('synthetic unavailable server')
            test.request = rejected
            with self.assertRaisesRegex(AssertionError, 'session cleanup failed'):
                test.close()

    def test_cleanup_only_removes_this_gateway_pool_and_reports_failure(self):
        with tempfile.TemporaryDirectory() as data:
            test = runner.E2E.__new__(runner.E2E)
            test.sessions, test.processes, test.handles = [], [], []
            test.args, test.data = SimpleNamespace(keep_data=True), Path(data)
            test.pool = 'ci-test'
            with patch('gateway_fixture.subprocess.check_output', return_value='a\nb\n') as listing, \
                    patch('gateway_fixture.subprocess.run') as remove:
                test.close()
                listing.assert_called_once_with(
                    ['docker', 'ps', '-aq', '--filter', 'label=grasp.gateway.id=ci-test'], text=True,
                )
                remove.assert_called_once_with(['docker', 'rm', '-fv', 'a', 'b'], check=True)
                remove.side_effect = OSError('synthetic cleanup failure')
                with self.assertRaisesRegex(AssertionError, 'sandbox cleanup failed'):
                    test.close()

    def test_gateway_fixture_keeps_registration_on_the_pool(self):
        from gateway_fixture import gateway_environment, server_pool
        with tempfile.TemporaryDirectory() as data, \
                patch('gateway_fixture.subprocess.check_output', return_value='172.17.0.1\n'), \
                patch('gateway_fixture.subprocess.run') as generate:
            env = {}
            tls = Path(data) / 'runner-tls'
            pool = gateway_environment(Path(data), 'synthetic', 18443, env, control_port=18090)
            self.assertEqual(pool['SBGW_CONTROL_ADDR'], '127.0.0.1:18090')
            self.assertEqual(server_pool(pool), {
                'id': pool['SBGW_POOL_ID'], 'control_url': 'http://127.0.0.1:18090', 'api_key': 'synthetic',
            })
            self.assertEqual(pool['SBGW_RUNNER_ADDR'], '172.17.0.1:18443')
            self.assertEqual(pool['SBGW_RUNNER_TLS_DIR'], str(tls))
            self.assertEqual(pool['SBGW_RUNNER_URL'], 'wss://172.17.0.1:18443/runner')
            self.assertEqual(pool['SBGW_RUNNER_CA_FILE'], str(tls / 'tls.crt'))
            self.assertRegex(pool['SBGW_POOL_ID'], r'^ci-[a-f0-9]{16}$')
            self.assertEqual(generate.call_args.args[0][-2:], [tls, '172.17.0.1'])


spec = importlib.util.spec_from_file_location('bilingual', Path(__file__).with_name('test-bilingual-real-model.py'))
bilingual = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bilingual)


class BilingualRegressionTests(unittest.TestCase):
    def make_run(self, language):
        run = bilingual.Run.__new__(bilingual.Run)
        run.lang, run.copy = language, bilingual.COPY[language]
        run.args, run.report = SimpleNamespace(turn_timeout=20), {}
        run.conversation_agent = 'Conversation'
        run.procs, run.log = [], Mock()
        return run

    def test_wrong_language_after_report_preview_or_rounding_fails(self):
        mixed = 'English ' * 5000 + '中'
        self.assertEqual(bilingual.han_share(mixed), 0)
        for language, text in [('en', mixed), ('zh-CN', 'English'), ('en', '')]:
            with self.subTest(language=language), self.assertRaises(AssertionError):
                bilingual.check_language(language, 'reply', [text])

    def test_both_languages_complete_with_agent_evidence(self):
        for language, sample in [('en', 'Finished the task'), ('zh-CN', '任务已完成')]:
            with self.subTest(language=language):
                run = self.make_run(language)
                run.req = Mock(side_effect=[
                    {'id': 'project', 'defaultSpaceId': 'space'},
                    {'id':'space','taskId':'task','kind':'default'},
                    {'id': 'conversation', 'projectId': 'project', 'spaceId': 'space'},
                    {'waiting': 1, 'userMsgId': 'first'},
                    {'status':'running'},
                    {'messages': [{'role': 'assistant', 'status': 'ok', 'content': sample}], 'hasMore': False},
                ])
                run.conversation()
                project = run.req.call_args_list[0]
                self.assertEqual(project.args[0], '/api/projects')
                self.assertTrue(project.args[1]['name'])
                self.assertEqual(uuid.UUID(project.args[1]['requestId']).version, 4)
                self.assertEqual(run.req.call_args_list[2].args[1]['projectId'], 'project')
                self.assertEqual(run.req.call_args_list[2].args[1]['spaceId'], 'space')
                self.assertNotIn('text', run.req.call_args_list[2].args[1])
                path, body = run.req.call_args_list[3].args
                self.assertEqual(path, '/api/conversations/conversation/turns')
                self.assertEqual(body['text'], run.copy['conversation'])
                self.assertEqual(uuid.UUID(body['clientMessageId']).version, 4)
                self.assertEqual(run.report['conversation']['reply'], sample)

    def test_missing_project_binding_fails(self):
        run = self.make_run('en')
        run.req = Mock(side_effect=[
            {'id': 'project', 'defaultSpaceId': 'space'},
            {'id': 'space'},
            {'id': 'conversation', 'projectId': 'other'},
        ])
        with self.assertRaises(AssertionError):
            run.conversation()

    def test_setup_uses_a_fresh_password_each_time(self):
        run = self.make_run('en')
        run.args.server, run.args.gateway, run.args.runtime_bundle, run.args.sandbox_image = 'server', 'gateway', 'bundle', 'image'
        run.base = 'http://127.0.0.1:1234'
        run.launch, run.wait, run.req = Mock(), Mock(), Mock()
        databases = [SimpleNamespace(server_redis=f'redis://server-{n}/0', gateway={'SBGW_DB_DSN': f'postgresql://db/gateway_{n}'}) for n in range(2)]
        with tempfile.TemporaryDirectory() as directory, \
                patch.object(bilingual, 'gateway_environment', return_value={'SBGW_POOL_ID': 'ci-test', 'SBGW_CONTROL_ADDR': '127.0.0.1:18090', 'SBGW_API_KEYS': 'synthetic'}), \
                patch.object(bilingual, 'wait_gateway') as ready, \
                patch.object(bilingual, 'provision_postgres', side_effect=databases), \
                patch.object(bilingual, 'provision_storage', autospec=True) as provision, \
                patch.object(bilingual.subprocess, 'check_output', return_value='code'):
            run.data = Path(directory)
            run.start_platform()
            run.start_platform()
            self.assertEqual([call.args[2] for call in provision.call_args_list], databases)
            self.assertEqual([call.args[1]['GRASP_REDIS_URL'] for call in run.launch.call_args_list if call.args[2] == 'server'],
                             [db.server_redis for db in databases])
            gateway_dsns = [call.args[1]['SBGW_DB_DSN'] for call in run.launch.call_args_list if call.args[2] == 'gateway']
            self.assertEqual([call.args[0]["SBGW_DB_DSN"] for call in ready.call_args_list], gateway_dsns)
            self.assertEqual(gateway_dsns, [db.gateway['SBGW_DB_DSN'] for db in databases])
        passwords = [call.args[1]['password'] for call in run.req.call_args_list]
        self.assertEqual(len(set(passwords)), 2)


if __name__ == '__main__':
    unittest.main()
