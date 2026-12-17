"""Contracts which prevent accidental gaps in the integration matrix."""
import importlib.util
import itertools
import json
from pathlib import Path
import unittest
from unittest.mock import Mock, patch
from types import SimpleNamespace
import tempfile

spec = importlib.util.spec_from_file_location('agent_switching', Path(__file__).with_name('test-agent-switching.py'))
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)


class MatrixContracts(unittest.TestCase):
    def test_every_directed_pair_is_exercised_once(self):
        names = ['cursor', 'claude_code', 'codebuddy', 'trae', 'opencode', 'codex', 'deepseek_harness', 'kimi_code']
        walk = runner.directed_walk(names)
        edges = list(zip(walk, walk[1:]))
        self.assertEqual(len(walk), 57)
        self.assertEqual(len(set(edges)), 56)
        self.assertEqual(set(edges), set(itertools.permutations(names, 2)))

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
            test.args, test.data, test.gateway = SimpleNamespace(keep_data=True), Path(data), None
            def rejected(*_args, **_kwargs):
                raise ConnectionError('synthetic unavailable server')
            test.request = rejected
            with self.assertRaisesRegex(AssertionError, 'session cleanup failed'):
                test.close()

    def test_leftover_gateway_sandboxes_are_deleted_or_reported(self):
        with tempfile.TemporaryDirectory() as data:
            test = runner.E2E.__new__(runner.E2E)
            test.sessions, test.processes, test.handles = [], [], []
            test.args, test.data = SimpleNamespace(keep_data=True), Path(data)
            test.gateway, test.gateway_key = 'http://gateway', 'key'
            deleted = []
            def gateway(path, body=None, method=None, base=None, headers=None):
                self.assertEqual((base, headers), ('http://gateway', {'Authorization': 'Bearer key'}))
                if method == 'DELETE':
                    deleted.append(path)
                    return None
                return {'sandboxes': [{'id': 'a'}, {'id': 'b'}]}
            test.request = gateway
            test.close()
            self.assertEqual(deleted, ['/api/v1/sandboxes/a', '/api/v1/sandboxes/b'])
            def unavailable(*_args, **_kwargs):
                raise ConnectionError('synthetic unavailable gateway')
            test.request = unavailable
            with self.assertRaisesRegex(AssertionError, 'sandbox cleanup failed'):
                test.close()


spec = importlib.util.spec_from_file_location('bilingual', Path(__file__).with_name('test-bilingual-real-model.py'))
bilingual = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bilingual)


class ClarifyDialogueTest(unittest.TestCase):
    def setUp(self):
        self.run = bilingual.Run.__new__(bilingual.Run)
        self.run.req = Mock()
        self.detail = {'workflowSession': {'id': 'session', 'transcript': {'turns': {
            'first': {'nodeId': 'clarify'}, 'confirm': {'nodeId': 'clarify', 'control': True},
            'next': {'nodeId': 'implement'},
        }}}}

    def test_only_mapped_public_clarify_dialogue(self):
        self.run.req.return_value = [
            {'id': 'first', 'role': 'user', 'content': 'hello'},
            {'turnId': 'first', 'role': 'assistant', 'content': 'answer', 'status': 'ok'},
            {'id': 'confirm', 'role': 'user', 'content': 'control'},
            {'turnId': 'confirm', 'role': 'assistant', 'content': 'confirmed', 'status': 'ok'},
            {'turnId': 'next', 'role': 'assistant', 'content': 'implementation'},
            {'turnId': 'first', 'role': 'system', 'content': 'system'},
            {'role': 'user', 'id': 'unknown', 'content': 'unknown'},
        ]
        self.assertEqual(self.run.clarify_dialogue(self.detail), [
            {'role': 'user', 'text': 'hello'}, {'role': 'agent', 'text': 'answer'},
            {'role': 'agent', 'text': 'confirmed'},
        ])
        self.run.req.assert_called_once_with('/api/solo/sessions/session/messages')

    def test_missing_mapping_or_failed_reply_cannot_look_like_an_empty_chat(self):
        with self.assertRaisesRegex(AssertionError, 'attribution'):
            self.run.clarify_dialogue({'workflowSession': {'id': 'session'}})
        self.run.req.assert_not_called()
        self.run.req.return_value = [{'role': 'assistant', 'turnId': 'first', 'status': 'failed'}]
        with self.assertRaisesRegex(AssertionError, 'failed'):
            self.run.clarify_dialogue(self.detail)

    @patch.object(bilingual.time, 'sleep')
    def test_workflow_sends_once_and_confirms_after_reply(self, _sleep):
        run = self.run
        run.copy, run.workflow_id, run.report = {'feature': 'hello'}, 'wf', {}
        run.args = SimpleNamespace(run_timeout=10, clarify_rounds=2)
        run.log, run.collect = Mock(), Mock()
        waiting = dict(self.detail, status='waiting_human', nodeRuns={'clarify': {'status': 'waiting_human'}})
        opening = {'role': 'user', 'id': 'first', 'content': 'hello'}
        done = {'status': 'completed'}
        run.req.side_effect = [
            {'id': 'r'}, waiting, [], None, waiting, [opening],
            waiting, [opening, {'role': 'assistant', 'turnId': 'first', 'status': 'ok', 'content': 'ready'}],
            [{'name': 'plan.json'}, {'name': 'clarified_requirement.json'}], None, done,
        ]
        run.workflow()
        self.assertEqual([c.args for c in run.req.call_args_list if c.args[0].endswith('/reply')], [
            ('/api/runs/r/nodes/clarify/reply', {'text': 'hello'}),
            ('/api/runs/r/nodes/clarify/reply', {'text': '', 'force': True}),
        ])
        run.collect.assert_called_once_with('r', done)


class BilingualRegressionTests(unittest.TestCase):
    def completed_run(self, sample):
        return {'status': 'completed', 'nodeRuns': {'implement': {'outputMd': sample}},
                'workflowSession': {'id': 'chat', 'transcript': {'turns': {'q': {'nodeId': 'clarify'}}}}}

    def clarify_answer(self, text):
        return [{'role': 'assistant', 'turnId': 'q', 'status': 'ok', 'content': text}]

    def make_run(self, language):
        run = bilingual.Run.__new__(bilingual.Run)
        run.lang, run.copy = language, bilingual.COPY[language]
        run.args = SimpleNamespace(skip_solo=False, skip_workflow=False, run_timeout=20, turn_timeout=20)
        run.report = {'onboarding': {'prompts': {'implement': 'task'}}}
        run.workflow_id, run.solo_agent = 'wf', 'Solo'
        run.seed_commit, run.repo = 'seed', 'demo.git'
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
                    {'id': 'solo'}, {'agentLanguage': language}, [{'role': 'assistant', 'status': 'ok', 'content': sample}],
                    {'id': 'run'}, self.completed_run(sample),
                    self.clarify_answer(sample), [{'id': 'a', 'name': 'plan.json'}], {'content': sample},
                ])
                with patch.object(bilingual.subprocess, 'check_output', return_value=sample):
                    run.scenarios()
                self.assertEqual(run.report['run']['status'], 'completed')
                self.assertEqual(run.report['solo']['reply'], sample)

    def test_workflow_checks_final_state_deadline_and_artifact_contents(self):
        for status in ('failed', 'cancelled', 'timeout'):
            with self.subTest(status=status):
                run = self.make_run('en')
                run.req = Mock(side_effect=[{'id': 'run', 'status': 'running'}, {'status': status}])
                if status == 'timeout':
                    run.args.run_timeout = 0
                with self.assertRaisesRegex((AssertionError, TimeoutError), 'ended with|timed out'):
                    run.workflow()
        run = self.make_run('en')
        run.req = Mock(side_effect=[self.clarify_answer('Ready'), [{'id': 'a'}], {'content': 'x'*5000+'中'}])
        with patch.object(bilingual.subprocess, 'check_output', return_value='done'), self.assertRaisesRegex(AssertionError, 'artifacts'):
            run.collect('run', self.completed_run('Done'))

    def test_english_commit_in_a_chinese_run_still_fails(self):
        run = self.make_run('zh-CN')
        run.req = Mock(side_effect=[self.clarify_answer('就绪'), [{'id': 'a'}], {'content': '计划'}])
        with patch.object(bilingual.subprocess, 'check_output', return_value='feat: add tests'), \
                self.assertRaisesRegex(AssertionError, 'new commit messages'):
            run.collect('run', self.completed_run('完成'))

    def test_solo_failure_keeps_workflow_and_failure_report(self):
        run = self.make_run('en')
        run.req = Mock(side_effect=[
            {'id': 'solo'}, {'agentLanguage': 'en'}, [{'role': 'assistant', 'status': 'failed', 'content': 'Partial'}],
        ])
        run.workflow = Mock()
        with tempfile.TemporaryDirectory() as directory:
            run.out = Path(directory)
            with patch.object(bilingual, 'Run', return_value=run), patch.object(run, 'start_git'), \
                 patch.object(run, 'start_platform'), patch.object(run, 'onboard'), \
                 patch('sys.argv', ['runner', '--lang', 'en', '--output', directory, '--server', 's', '--gateway', 'g',
                                    '--runtime-bundle', 'r', '--sandbox-image', 'i']), self.assertRaisesRegex(RuntimeError, 'Solo reply'):
                bilingual.main()
            run.workflow.assert_called_once()
            report = json.loads((run.out/'report.json').read_text())
            self.assertIn('soloError', report)
            self.assertIn('error', report)
        run.args.skip_solo = True
        run.scenarios()

    def test_setup_uses_a_fresh_password_each_time(self):
        run = self.make_run('en')
        run.args.server, run.args.gateway, run.args.runtime_bundle, run.args.sandbox_image = 'server', 'gateway', 'bundle', 'image'
        run.base = 'http://127.0.0.1:1234'
        run.launch, run.wait, run.req = Mock(), Mock(), Mock()
        with tempfile.TemporaryDirectory() as directory, patch.object(bilingual.subprocess, 'check_output', return_value='code'):
            run.data = Path(directory)
            run.start_platform()
            run.start_platform()
        passwords = [call.args[1]['password'] for call in run.req.call_args_list]
        self.assertEqual(len(set(passwords)), 2)


if __name__ == '__main__':
    unittest.main()
