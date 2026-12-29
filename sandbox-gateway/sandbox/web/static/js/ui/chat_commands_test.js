import assert from 'node:assert/strict';
import {test} from 'node:test';
import {compactCopy} from './chat_commands.js';

test('only a completed compaction claims success in the sandbox transcript', () => {
    const summary = compactCopy({state: 'completed'});
    assert.doesNotMatch(summary.detail, /tokens/);
    assert.match(compactCopy({state: 'completed', beforeTokens: 128}).detail, /压缩前上下文大小 128 tokens/);
    assert.match(compactCopy({state: 'completed', afterTokens: 80}).detail, /压缩后上下文大小 80 tokens/);
    assert.match(compactCopy({state: 'completed', beforeTokens: 901, afterTokens: 0}).detail, /901 → 0 tokens/);
    assert.match(summary.detail, /原会话中生成摘要/);
    assert.match(compactCopy({state: 'completed', trimmed: true}).detail, /裁剪/);
    for (const state of ['failed', 'unknown', 'cancelled', 'skipped', 'unsupported', 'unexpected']) {
        const copy = compactCopy({state});
        assert.notEqual(copy.status, summary.status);
        assert.equal(copy.detail, undefined);
    }
});
