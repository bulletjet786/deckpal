#!/usr/bin/env node
/**
 * Local End-to-End Integration Test for DeckPal Embedded Ruffle WASM + Yanlong Legend + Steam Deck Gamepad Adapter.
 *
 * Verifies:
 *  1. Real `deckpal flash-serve` binary serves embedded Ruffle WASM (`application/wasm`) and `yanlong1.swf` offline.
 *  2. Real headless Chromium boots Ruffle 0.8.0 and renders 《炎龙传说 1.0》 cleanly without JS errors.
 *  3. Real gameplay entry (剧情模式 -> 新开游戏) succeeds and renders live gameplay frames.
 *  4. Steam Deck Gamepad Path A (HTML5 navigator.getGamepads() -> KeyboardEvent) moves/attacks/jumps and visually changes frames.
 *  5. Steam Deck Gamepad Path B (Go evdev -> SSE /api/gamepad/events -> KeyboardEvent) dispatches exact keys cleanly.
 *  6. Focus-loss (`blur`) automatically releases all held keys (anti-stuck-key guarantee).
 *  7. `Select` button cleanly toggles the gamepad HUD overlay.
 */

import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import assert from 'node:assert/strict';
import { spawn, execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const ROOT_DIR = path.resolve(__dirname, '..');
const OUT_DIR = process.env.E2E_OUT_DIR || path.join(os.tmpdir(), 'deckpal-flash-e2e-' + Date.now());
fs.mkdirSync(OUT_DIR, { recursive: true });

function findChrome() {
  const candidates = [
    process.env.CHROME_BIN,
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/Applications/Chromium.app/Contents/MacOS/Chromium',
    '/usr/bin/google-chrome',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
  ].filter(Boolean);
  for (const c of candidates) {
    if (fs.existsSync(c)) return c;
  }
  throw new Error('Google Chrome / Chromium binary not found. Set CHROME_BIN to override.');
}

function sleep(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

async function waitForCDP(port, timeoutMs = 10000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const resp = await fetch(`http://127.0.0.1:${port}/json/list`);
      if (resp.ok) {
        const list = await resp.json();
        const page = list.find((t) => t.type === 'page' && t.webSocketDebuggerUrl);
        if (page) return page.webSocketDebuggerUrl;
      }
    } catch {}
    await sleep(150);
  }
  throw new Error('Timed out waiting for Chrome DevTools Protocol');
}

class CDPClient {
  constructor(ws) {
    this.ws = ws;
    this.nextId = 1;
    this.pending = new Map();
    this.exceptions = [];
    this.consoleLogs = [];
    this.failedRequests = [];

    ws.onmessage = (ev) => {
      const msg = JSON.parse(ev.data);
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id);
        this.pending.delete(msg.id);
        if (msg.error) reject(new Error(msg.error.message));
        else resolve(msg.result);
        return;
      }
      if (msg.method === 'Runtime.exceptionThrown') {
        this.exceptions.push(msg.params.exceptionDetails?.text || 'unknown exception');
      } else if (msg.method === 'Runtime.consoleAPICalled') {
        const text = (msg.params.args || []).map((a) => a.value ?? a.description ?? '').join(' ');
        this.consoleLogs.push(`[${msg.params.type}] ${text}`);
      } else if (msg.method === 'Network.responseReceived') {
        const { url, status } = msg.params.response;
        if (url.startsWith('http://127.0.0.1') && status >= 400) {
          this.failedRequests.push(`${status} ${url}`);
        }
      }
    };
  }

  send(method, params = {}, timeoutMs = 15000) {
    return new Promise((resolve, reject) => {
      const id = this.nextId++;
      const timer = setTimeout(() => {
        if (this.pending.has(id)) {
          this.pending.delete(id);
          reject(new Error(`CDP ${method} timed out after ${timeoutMs}ms`));
        }
      }, timeoutMs);
      this.pending.set(id, {
        resolve: (v) => { clearTimeout(timer); resolve(v); },
        reject: (e) => { clearTimeout(timer); reject(e); },
      });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }

  async evalJSON(expression) {
    const res = await this.send('Runtime.evaluate', {
      expression: `JSON.stringify(${expression})`,
      returnByValue: true,
      awaitPromise: true,
    });
    if (res.exceptionDetails) {
      throw new Error('Eval failed: ' + (res.exceptionDetails.text || JSON.stringify(res.exceptionDetails)));
    }
    return res.result.value === undefined ? undefined : JSON.parse(res.result.value);
  }

  async click(x, y) {
    await this.send('Input.dispatchMouseEvent', { type: 'mouseMoved', x, y });
    await sleep(60);
    await this.send('Input.dispatchMouseEvent', { type: 'mousePressed', x, y, button: 'left', buttons: 1, clickCount: 1 });
    await sleep(90);
    await this.send('Input.dispatchMouseEvent', { type: 'mouseReleased', x, y, button: 'left', buttons: 0, clickCount: 1 });
  }

  async screenshot(filename) {
    const res = await this.send('Page.captureScreenshot', { format: 'png' });
    const buf = Buffer.from(res.data, 'base64');
    const fullPath = path.join(OUT_DIR, filename);
    fs.writeFileSync(fullPath, buf);
    return { fullPath, buf };
  }
}

async function run() {
  const chromeBin = findChrome();
  const binPath = path.join(OUT_DIR, 'deckpal-test-bin');

  console.log('[1/7] Building deckpal binary for local E2E test...');
  execFileSync('go', ['build', '-o', binPath, './cmd/deckpal'], {
    cwd: ROOT_DIR,
    stdio: 'inherit',
  });

  console.log('[2/7] Starting `deckpal flash-serve --addr 127.0.0.1:0`...');
  const srvProc = spawn(binPath, ['flash-serve', '--addr', '127.0.0.1:0'], {
    cwd: ROOT_DIR,
    stdio: ['ignore', 'pipe', 'pipe'],
  });

  const targetURL = await new Promise((resolve, reject) => {
    let buf = '';
    const timer = setTimeout(() => reject(new Error('flash-serve startup timeout')), 10000);
    srvProc.stdout.on('data', (chunk) => {
      buf += chunk.toString();
      const match = buf.match(/READY (http:\/\/127\.0\.0\.1:\d+\/\?game=\S+)/);
      if (match) {
        clearTimeout(timer);
        resolve(match[1]);
      }
    });
    srvProc.stderr.on('data', (chunk) => process.stderr.write(chunk));
    srvProc.on('exit', (code) => {
      clearTimeout(timer);
      reject(new Error(`flash-serve exited prematurely with code ${code}`));
    });
  });

  const baseURL = new URL(targetURL).origin;
  console.log(`      Server ready at ${targetURL}`);

  const debugPort = 20000 + Math.floor(Math.random() * 5000);
  const userDataDir = path.join(OUT_DIR, 'chrome-profile');
  fs.mkdirSync(userDataDir, { recursive: true });

  const chrome = spawn(
    chromeBin,
    [
      '--headless=new',
      '--no-sandbox',
      '--disable-gpu-sandbox',
      '--use-gl=angle',
      '--use-angle=swiftshader-webgl',
      '--enable-webgl',
      '--ignore-gpu-blocklist',
      '--autoplay-policy=no-user-gesture-required',
      `--remote-debugging-port=${debugPort}`,
      `--user-data-dir=${userDataDir}`,
      '--window-size=1280,800',
      'about:blank',
    ],
    { stdio: 'ignore' }
  );

  try {
    const wsUrl = await waitForCDP(debugPort);
    const ws = new WebSocket(wsUrl);
    await new Promise((resolve, reject) => {
      ws.onopen = resolve;
      ws.onerror = reject;
    });
    const cdp = new CDPClient(ws);

    await cdp.send('Runtime.enable');
    await cdp.send('Page.enable');
    await cdp.send('Network.enable');
    // Match Steam Deck native 1280x800 16:10 viewport!
    await cdp.send('Emulation.setDeviceMetricsOverride', {
      width: 1280,
      height: 800,
      deviceScaleFactor: 1,
      mobile: false,
    });

    // Install controllable W3C Standard Gamepad mock before page load
    await cdp.send('Page.addScriptToEvaluateOnNewDocument', {
      source: `
        window.__mockPad = {
          id: "Steam Virtual Gamepad (STANDARD GAMEPAD)",
          index: 0,
          connected: true,
          mapping: "standard",
          axes: [0, 0, 0, 0],
          buttons: Array.from({ length: 17 }, () => ({ pressed: false, touched: false, value: 0 })),
          timestamp: performance.now()
        };
        Object.defineProperty(navigator, "getGamepads", {
          configurable: true,
          value: () => [window.__mockPad]
        });
      `,
    });

    console.log('[3/7] Navigating headless Chrome (1280x800 Steam Deck viewport) to player...');
    await cdp.send('Page.navigate', { url: targetURL });

    // Wait for Ruffle + Yanlong SWF + SSE to become ready
    let status = null;
    for (let i = 0; i < 60; i++) {
      await sleep(250);
      try {
        status = await cdp.evalJSON('window.__deckpal && window.__deckpal.getStatus()');
        if (status && status.loaded && status.sseConnected && status.webGamepadConnected) break;
      } catch {}
    }

    assert.ok(status, 'window.__deckpal.getStatus() did not return status');
    assert.equal(status.error, null, `Player reported error: ${status.error}`);
    assert.equal(status.loaded, true, 'Ruffle player did not finish loading SWF');
    assert.equal(status.gameId, 'yanlong1', 'Expected yanlong1 game');
    assert.equal(status.sseConnected, true, 'SSE gamepad bridge did not connect');
    assert.equal(status.webGamepadConnected, true, 'HTML5 Gamepad mock not detected');
    assert.equal(cdp.exceptions.length, 0, `Uncaught page exceptions: ${cdp.exceptions.join('; ')}`);
    assert.equal(cdp.failedRequests.length, 0, `Failed local HTTP requests: ${cdp.failedRequests.join('; ')}`);

    // Wait for VLUX intro animation to finish and land on 《炎龙传说》 main menu
    await sleep(4500);
    const titleShot = await cdp.screenshot('01_title.png');
    assert.ok(titleShot.buf.length > 20000, 'Title screenshot unexpectedly small / blank');
    console.log(`      Title screen rendered (${titleShot.buf.length} bytes)`);

    console.log('[4/7] Entering 《炎龙传说 1.0》 Story Mode (剧情模式 -> 新开游戏 -> 跳过开场进入实机战斗)...');
    // Compute stage bounding rect dynamically so clicks stay accurate regardless of HUD height
    const rect = await cdp.evalJSON('window.__deckpal.getPlayer().getBoundingClientRect()');
    const stageH = rect.height;
    const stageW = stageH * 1.5; // Yanlong 1.0 native 3:2 aspect ratio (576x384 / 750x500)
    const stageX = rect.left + (rect.width - stageW) / 2;
    const stageY = rect.top;
    const stagePt = (nx, ny) => [Math.round(stageX + stageW * nx), Math.round(stageY + stageH * ny)];

    // Click 剧情模式 (~15% X, ~44% Y of Flash stage)
    const [storyX, storyY] = stagePt(0.15, 0.44);
    await cdp.click(storyX, storyY);
    await sleep(300);
    await cdp.click(storyX, storyY);
    await sleep(1000);
    const storyMenuShot = await cdp.screenshot('02_story_menu.png');
    assert.notEqual(
      Buffer.compare(titleShot.buf, storyMenuShot.buf),
      0,
      'Clicking 剧情模式 did not change the rendered screen'
    );

    // Click 新开游戏 (~15% X, ~44% Y of Flash stage)
    await cdp.click(storyX, storyY);
    await sleep(300);
    await cdp.click(storyX, storyY);
    await sleep(1600);

    // Click 跳过 (bottom-right of intro cutscene: ~88% X, ~94% Y of Flash stage)
    const [skipX, skipY] = stagePt(0.88, 0.94);
    await cdp.click(skipX, skipY);
    await sleep(300);
    await cdp.click(skipX, skipY);
    await sleep(2200);

    const gameplayBefore = await cdp.screenshot('03_gameplay_entry.png');
    assert.notEqual(
      Buffer.compare(storyMenuShot.buf, gameplayBefore.buf),
      0,
      'Entering gameplay after skipping intro did not change screen'
    );
    console.log('      Entered live gameplay stage!');

    console.log('[5/7] Testing Steam Deck Gamepad API -> KeyboardEvent mapping (Move Right + X Attack + A Jump)...');
    await cdp.evalJSON('window.__deckpal.clearDispatchedKeys() || true');

    // Hold D-Pad Right (button 15 -> KeyD) for 800ms to walk Yanlong right, then Attack (X -> KeyJ) & Jump (A -> KeyK)
    await cdp.evalJSON(`(() => { window.__mockPad.buttons[15] = { pressed: true, touched: true, value: 1 }; return true; })()`);
    await sleep(800);
    await cdp.evalJSON(`(() => { window.__mockPad.buttons[2] = { pressed: true, touched: true, value: 1 }; return true; })()`);
    await sleep(250);
    await cdp.evalJSON(`(() => { window.__mockPad.buttons[2] = { pressed: false, touched: false, value: 0 }; window.__mockPad.buttons[0] = { pressed: true, touched: true, value: 1 }; return true; })()`);
    await sleep(280);
    const gameplayMidAction = await cdp.screenshot('04_after_gamepad_input.png');
    await cdp.evalJSON(`(() => { window.__mockPad.buttons[15] = { pressed: false, touched: false, value: 0 }; window.__mockPad.buttons[0] = { pressed: false, touched: false, value: 0 }; return true; })()`);
    await sleep(250);

    const dispatchedA = await cdp.evalJSON('window.__deckpal.getDispatchedKeys()');
    const statusAfterA = await cdp.evalJSON('window.__deckpal.getStatus()');

    const hasEvent = (list, type, code) => list.some((e) => e.type === type && e.code === code);
    assert.ok(hasEvent(dispatchedA, 'keydown', 'KeyD') && hasEvent(dispatchedA, 'keyup', 'KeyD'), 'Missing KeyD down/up for dpad_right');
    assert.ok(hasEvent(dispatchedA, 'keydown', 'KeyJ') && hasEvent(dispatchedA, 'keyup', 'KeyJ'), 'Missing KeyJ down/up for X (attack)');
    assert.ok(hasEvent(dispatchedA, 'keydown', 'KeyK') && hasEvent(dispatchedA, 'keyup', 'KeyK'), 'Missing KeyK down/up for A (jump)');
    assert.deepEqual(statusAfterA.heldKeys, [], `Expected 0 stuck keys after release, got: ${JSON.stringify(statusAfterA.heldKeys)}`);
    assert.notEqual(
      Buffer.compare(gameplayBefore.buf, gameplayMidAction.buf),
      0,
      'Gamepad input did not cause any visual change on gameplay canvas'
    );
    console.log(`      Gamepad API verified (${dispatchedA.length} key events dispatched, 0 stuck keys, frame visually updated).`);

    console.log('[6/7] Testing DeckPal Go evdev -> SSE Bridge (/api/gamepad/inject -> Browser -> Ruffle)...');
    await cdp.evalJSON('window.__deckpal.clearDispatchedKeys() || true');
    const postEvent = async (body) => {
      const r = await fetch(`${baseURL}/api/gamepad/inject`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      assert.equal(r.status, 200, 'POST /api/gamepad/inject failed');
    };
    await postEvent({ type: 'button', button: 'b', pressed: true, source: 'evdev' });
    await sleep(180);
    await postEvent({ type: 'button', button: 'b', pressed: false, source: 'evdev' });
    await sleep(180);

    const dispatchedB = await cdp.evalJSON('window.__deckpal.getDispatchedKeys()');
    assert.ok(
      dispatchedB.some((e) => e.type === 'keydown' && e.code === 'KeyL' && e.source.includes('evdev')),
      `Expected SSE evdev KeyL keydown, got: ${JSON.stringify(dispatchedB)}`
    );
    assert.ok(
      dispatchedB.some((e) => e.type === 'keyup' && e.code === 'KeyL' && e.source.includes('evdev')),
      `Expected SSE evdev KeyL keyup, got: ${JSON.stringify(dispatchedB)}`
    );
    console.log('      SSE evdev bridge verified (B -> KeyL down/up).');

    console.log('[7/7] Testing blur anti-stuck-key protection & Select HUD toggle...');
    await cdp.evalJSON('window.__deckpal.clearDispatchedKeys() || true');
    await cdp.evalJSON(`(() => { window.__mockPad.buttons[14] = { pressed: true, touched: true, value: 1 }; return true; })()`);
    await sleep(150);
    let midStatus = await cdp.evalJSON('window.__deckpal.getStatus()');
    assert.ok(midStatus.heldKeys.includes('KeyA'), 'Expected KeyA to be held before blur');

    // Simulate window blur while key is still held down -> must release KeyA cleanly
    await cdp.evalJSON(`(() => {
      window.__mockPad.buttons[14] = { pressed: false, touched: false, value: 0 };
      window.dispatchEvent(new Event('blur'));
      return true;
    })()`);
    await sleep(120);
    const afterBlur = await cdp.evalJSON('window.__deckpal.getStatus()');
    const blurKeys = await cdp.evalJSON('window.__deckpal.getDispatchedKeys()');
    assert.deepEqual(afterBlur.heldKeys, [], 'Blur did not clear heldKeys');
    assert.ok(hasEvent(blurKeys, 'keyup', 'KeyA'), 'Blur did not dispatch keyup for held KeyA');

    // Toggle HUD via Select button (index 8)
    const hudBefore = afterBlur.hudVisible;
    await cdp.evalJSON(`(() => { window.__mockPad.buttons[8] = { pressed: true, touched: true, value: 1 }; return true; })()`);
    await sleep(120);
    await cdp.evalJSON(`(() => { window.__mockPad.buttons[8] = { pressed: false, touched: false, value: 0 }; return true; })()`);
    await sleep(120);
    const afterToggle = await cdp.evalJSON('window.__deckpal.getStatus()');
    assert.equal(afterToggle.hudVisible, !hudBefore, 'Select button did not toggle HUD visibility');

    assert.equal(cdp.exceptions.length, 0, `Uncaught JS exceptions during test: ${cdp.exceptions.join('; ')}`);
    assert.equal(cdp.failedRequests.length, 0, `Failed HTTP requests during test: ${cdp.failedRequests.join('; ')}`);

    console.log(`\nALL E2E CHECKS PASSED! Screenshots saved in: ${OUT_DIR}`);
    ws.close();
  } finally {
    chrome.kill('SIGKILL');
    srvProc.kill('SIGTERM');
    await sleep(300);
    try { fs.rmSync(userDataDir, { recursive: true, force: true }); } catch {}
    try { fs.rmSync(binPath, { force: true }); } catch {}
  }
}

run().catch((err) => {
  console.error('\nE2E TEST FAILED:', err);
  process.exit(1);
});
