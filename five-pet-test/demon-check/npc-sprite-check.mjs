// 隔离验证：原来用 16204（assets/anim 里没有这个形象）的 NPC 换成了有美术的形象，
// 服务端发下来的形象号要对，而且每个形象号在正式服的 assets/anim 里都要有档。
// 只连 8802 的隔离测试服与 GM 测试号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { existsSync } from 'node:fs';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const account = 'duotestb', character = '双宠乙';
const ASSETS = '/Users/dengdeng/Documents/Qoder/2026-12-06/5840703b/saserver-v0.2.3-darwin-arm64/assets/anim';
const checks = [];
const check = (name, passed, detail = {}) => { checks.push({ name, passed: !!passed, ...detail }); console.log(JSON.stringify({ name, passed: !!passed, ...detail })); };

// 楼层 → [x, y, 名字, 期望形象]
const want = [
  [2000, 57, 52, '警卫', 100437], [2000, 57, 52, '青年', 100190], [2000, 71, 92, '魔王挑战使者', 100407],
  [1100, 54, 95, '警卫人员', 100437],
  [3000, 90, 60, '警卫', 100437],
  [10003, 4, 44, '查罕族青年', 100190],
  [40, 1, 8, '海底通路的通关处', 100437],
  [117, 6, 5, '监狱的通关处', 100437],
];

function connect() {
  const ws = new WebSocket(endpoint), queue = [], listeners = new Set(), all = [];
  let sendTail = Promise.resolve();
  const client = {
    ws, queue, all, closed: false, objects: new Map(), sequence: 0,
    send(m) {
      assert.equal(new URL(ws.url).port, '8802');
      if (m.t === 'Login') assert.equal(m.account, account);
      if (m.t === 'GmCommand') assert.match(m.text, /^\/warp( |$)/);
      sendTail = sendTail.then(async () => {
        await delay(40);
        if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(m));
      });
      return sendTail;
    },
    wait(type, pred = () => true, ms = 12000, after = 0) {
      return new Promise((resolve, reject) => {
        const finish = (err, m) => { clearTimeout(timer); listeners.delete(test); err ? reject(err) : resolve(m); };
        const timer = setTimeout(() => finish(new Error(`timeout ${type}: ${JSON.stringify(queue.slice(-5))}`)), ms);
        const test = () => {
          const i = queue.findIndex(m => (Array.isArray(type) ? type.includes(m.t) : m.t === type) && m._seq > after && pred(m));
          if (i >= 0) finish(null, queue.splice(i, 1)[0]);
          else if (client.closed) finish(new Error('WebSocket closed'));
        };
        listeners.add(test); test();
      });
    },
    async barrier() { const seq = Date.now(); client.send({ t: 'Ping', seq }); await client.wait('Pong', m => m.seq === seq); },
    async gm(text) {
      await delay(100); const mark = client.sequence;
      client.send({ t: 'GmCommand', text });
      const m = await client.wait('ChatMsg', m => m.from === 'GM', 12000, mark);
      await client.barrier(); return m.text;
    },
    async close() {
      clearInterval(client.beat);
      if (!client.closed) { ws.close(); await new Promise(resolve => ws.addEventListener('close', resolve, { once: true })); }
    },
  };
  ws.addEventListener('message', event => {
    const m = fillDefaults(JSON.parse(String(event.data)));
    Object.defineProperty(m, '_seq', { value: ++client.sequence });
    if (m.t === 'Inventory') client.inventory = m;
    if (m.t === 'ObjAppear') for (const o of m.objs) client.objects.set(o.id, o);
    if (m.t === 'ObjDisappear') for (const o of m.objs ?? []) client.objects.delete(o.id ?? o);
    all.push(m); queue.push(m); for (const test of listeners) test();
  });
  ws.addEventListener('close', () => { client.closed = true; clearInterval(client.beat); for (const test of listeners) test(); });
  client.beat = setInterval(() => { if (ws.readyState === WebSocket.OPEN) client.send({ t: 'ClientBeat', seq: Date.now() }); }, 5000);
  return client;
}

async function login() {
  const c = connect(); await c.wait('Hello');
  c.send({ t: 'Login', account, password: createHash('md5').update('DuoTestOnly42!').digest('hex') });
  const auth = await c.wait('AuthResult'); assert.equal(auth.ok, true, auth.message);
  await c.wait('ServerList'); c.send({ t: 'SelectLine', id: 1 }); await c.wait('LineSelected');
  c.send({ t: 'CharList' }); const list = await c.wait('CharListResult');
  const char = list.chars.find(x => x.name === character); assert.ok(char, '需要已有的测试角色');
  c.send({ t: 'CharEnter', id: char.id });
  await c.wait('EnterFloor'); await c.wait('Pets'); await c.wait('Inventory'); await c.wait('GmMenu');
  c.send({ t: 'StayEncount', on: false }); c.send({ t: 'AutoBattle', on: false });
  await c.barrier();
  return c;
}

const c = await login();
try {
  for (const [fl, x, y, name, sprite] of want) {
    const mark = c.sequence;
    c.objects.clear();
    await c.gm(`/warp ${fl} ${x} ${y}`);
    await c.wait('EnterFloor', m => m.floor === fl, 12000, mark);
    await delay(600);
    const npc = [...c.objects.values()].find(o => o.name === name);
    check(`${fl} ${name} 形象是 ${sprite}`, npc?.sprite === sprite, { 实际: npc?.sprite, 场上: [...c.objects.values()].map(o => `${o.name}:${o.sprite}`).join(',') });
  }
  const sprites = [...new Set(want.map(w => w[4]))];
  for (const s of sprites) check(`assets/anim/${s}.json 存在`, existsSync(`${ASSETS}/${s}.json`));
  const left = [...c.objects.values()].filter(o => o.sprite === 16204);
  check('场上没有再用 16204 的 NPC', left.length === 0, { 剩下: left.map(o => o.name) });
} catch (error) {
  check('脚本异常', false, { error: error.message });
} finally {
  await c.close();
  const failed = checks.filter(x => !x.passed);
  console.log(JSON.stringify({ checks: checks.length, failed: failed.length }));
  process.exitCode = failed.length ? 1 : 0;
}
