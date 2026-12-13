"""Offline contracts for the real-model workflow probe."""
import importlib.util
from pathlib import Path
import unittest
from unittest.mock import Mock, patch
from types import SimpleNamespace

spec = importlib.util.spec_from_file_location('bilingual', Path(__file__).with_name('test-bilingual-real-model.py'))
probe = importlib.util.module_from_spec(spec)
spec.loader.exec_module(probe)


class ClarifyDialogueTest(unittest.TestCase):
    def setUp(self):
        self.run = probe.Run.__new__(probe.Run)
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

    @patch.object(probe.time, 'sleep')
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
