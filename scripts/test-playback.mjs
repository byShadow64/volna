// Run with `node --test scripts/test-playback.mjs`. Drive the actual page
// in virtual time. Neither the iframe nor the external API is downloaded.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { runInNewContext } from 'node:vm';

const html = readFileSync(new URL('../desktop/Playback.html', import.meta.url), 'utf8');
const scripts = [...html.matchAll(/<script\b[^>]*>([\s\S]*?)<\/script>/gi)];
assert.equal(scripts.length, 1);
const location = new URL('http://127.0.0.1:49152/test-only-token/');

function page(language = 'en', serverOK = true) {
    const ids = new Map([...html.matchAll(/\bid="([^"]+)"/g)].map(([, id]) =>
        [id, { textContent: '', value: 0 }]));
    const child = element => { ids.set(element.id, element); };
    ids.get('frame').appendChild = child;
    let api, events, now = 0, position = 0, state = -1;
    const posts = [];
    const tasks = new Set();
    function schedule(run, delay, repeat = false) {
        assert.ok(delay > 0);
        const task = { at: now + delay, repeat: repeat ? delay : 0, run };
        tasks.add(task);
        return task;
    }
    function advance(ms, rate = 0) {
        const end = now + ms;
        function tick(next) {
            position += ((next - now) / 1000) * rate;
            now = next;
        }
        // Timers are dispatched only when due. Stalls, seeks, document
        // suspension and playback rate are controlled independently.
        for (;;) {
            const task = [...tasks].sort((a, b) => a.at - b.at)[0];
            if (!task || task.at > end) break;
            tick(task.at);
            if (task.repeat) task.at += task.repeat;
            else tasks.delete(task);
            task.run();
        }
        tick(end);
    }
    const environment = {
        document: {
            title: 'Volna',
            documentElement: { lang: language },
            getElementById: id => ids.get(id),
            createElement: tag => ({ tag }),
            head: { appendChild: element => { api = element; } }
        },
        window: {},
        location,
        YT: {
            Player: function (id, settings) {
                assert.equal(ids.get(id).tag, 'iframe');
                events = settings.events;
                this.getPlayerState = () => state;
                this.getCurrentTime = () => position;
                this.pauseVideo = () => { state = 2; events.onStateChange({ data: state }); };
            }
        },
        performance: { now: () => now },
        setTimeout: schedule,
        setInterval: (run, delay) => schedule(run, delay, true),
        clearTimeout: id => tasks.delete(id),
        clearInterval: id => tasks.delete(id),
        fetch(path, options) {
            posts.push({ path, ...options });
            return Promise.resolve({ ok: serverOK });
        }
    };
    runInNewContext(scripts[0][1], environment, { filename: 'Playback.html', timeout: 1000 });
    assert.equal(api.src, 'https://www.youtube.com/iframe_api');
    const embed = new URL(ids.get('player').src);
    assert.equal(embed.origin, 'https://www.youtube-nocookie.com');
    assert.equal(embed.searchParams.get('origin'), location.origin);
    assert.ok(!embed.href.includes('test-only-token'));
    assert.equal(ids.get('player').referrerPolicy, 'strict-origin-when-cross-origin');

    return {
        init() { environment.window.onYouTubeIframeAPIReady(); events.onReady(); },
        change(value) { state = value; events.onStateChange({ data: value }); },
        error() { events.onError({ data: 150 }); },
        scriptError() { api.onerror(); },
        seek(value) { position = value; },
        advance,
        suspend(ms) {
            for (const task of tasks) if (task.at < now + ms) task.at = now + ms;
            now += ms;
            position += ms / 1000;
            advance(0);
        },
        text(id = 'result') { return ids.get(id).textContent; },
        progress() { return ids.get('progress').value; },
        paused() { return state === 2; },
        pending() { assert.equal(posts.length, 0); },
        sent(code) {
            assert.deepEqual(posts, [{
                path: location.pathname + code, method: 'POST', credentials: 'omit',
                cache: 'no-store', redirect: 'error'
            }]);
        }
    };
}

test('ready iframe without playback cannot report success', () => {
    const p = page();
    p.init();
    p.advance(84000);
    p.pending();
    p.advance(1000);
    p.sent('waiting');
    p.change(1);
    p.advance(15000, 1);
    p.sent('waiting');
});

for (const language of ['ru', 'en']) {
    test('ten seconds of observed playback, ' + language, () => {
        const p = page(language);
        p.init();
        p.change(1);
        p.advance(9750, 1);
        p.pending();
        p.advance(500, 1);
        p.sent('ok');
        assert.ok(p.paused());
        assert.equal(p.progress(), 10);
        assert.equal(p.text('time'), '10 / 10');
        assert.match(p.text(), language === 'ru' ? /10 секунд/ : /10 seconds/);
        p.change(0);
        p.error();
        p.advance(90000);
        p.sent('ok');
    });
}

test('playback rate cannot replace elapsed time or actual media progress', () => {
    for (const rate of [0.5, 2]) {
        const p = page();
        p.init();
        p.change(1);
        p.advance(6250, rate);
        p.pending();
        assert.equal(p.progress(), Math.min(rate, 1) * 6);
        p.advance(14000, rate);
        p.sent('ok');
        assert.ok(p.paused());
    }
});

test('a playing state with a frozen clock is inconclusive', () => {
    const p = page();
    p.init();
    p.change(1);
    p.advance(30000);
    p.sent('stalled');
    assert.equal(p.progress(), 0);
});

test('seeks, rewinds, invalid timestamps and tab suspension do not add progress', () => {
    const p = page();
    p.init();
    p.change(1);
    p.advance(2250, 1);
    const before = p.progress();
    assert.ok(before > 0);
    for (const jump of [70, 5, NaN, -10, Infinity, 15]) {
        p.seek(jump);
        p.advance(250);
        assert.equal(p.progress(), before);
    }
    p.suspend(14000);
    assert.equal(p.progress(), before);
    p.pending();
    p.change(0);
    p.sent('stalled');
});

test('a pause does not imply a network buffer underrun', () => {
    const p = page();
    p.init();
    p.change(3);
    p.change(1);
    p.advance(4250, 1);
    p.change(2);
    p.advance(12000);
    p.pending();
    p.change(1);
    p.advance(6250, 1);
    p.sent('ok');
});

test('an actual mid-stream buffering event is retained after recovery', () => {
    const p = page();
    p.init();
    p.change(1);
    p.advance(3250, 1);
    p.change(3);
    p.advance(4000);
    p.pending();
    p.change(1);
    p.advance(7250, 1);
    p.sent('interrupted');
});

test('API and player errors finish once, including late events', () => {
    const p = page();
    p.scriptError();
    p.advance(90000);
    p.sent('error');
    const q = page();
    q.init();
    q.change(1);
    q.advance(2500, 1);
    q.error();
    q.advance(90000, 1);
    q.sent('error');
});

test('expired local session leaves the result visible without a retry', async () => {
    const p = page('en', false);
    p.init();
    p.change(1);
    p.advance(15000, 1);
    await new Promise(resolve => setImmediate(resolve));
    p.sent('ok');
    assert.match(p.text('detail'), /only available in this tab/);
});
