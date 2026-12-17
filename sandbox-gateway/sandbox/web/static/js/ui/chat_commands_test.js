import assert from 'node:assert/strict';
import {test} from 'node:test';
import {compactCopy} from './chat_commands.js';

test('only a completed compaction claims success in the sandbox transcript', () => {
    const summary = compactCopy({state: 'completed'});
    assert.match(summary.detail, /原会话中生成摘要/);
    assert.match(compactCopy({state: 'completed', trimmed: true}).detail, /裁剪/);
    for (const state of ['failed', 'unknown', 'cancelled', 'skipped', 'unsupported', 'unexpected']) {
        const copy = compactCopy({state});
        assert.notEqual(copy.status, summary.status);
        assert.equal(copy.detail, undefined);
    }
});
