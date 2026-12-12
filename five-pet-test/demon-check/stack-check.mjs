// 隔离验证：相同道具能不能叠（最多 9 个）、丢弃是不是整叠丢、捡起来会不会叠回去。
// 只连 8802 的隔离测试服与 GM 测试号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const account = 'duotestb', character = '双宠乙';
const A = 13061;   // 精灵的羽毛：一般道具，没耐久没次数
const EQ = 0;      // 小斧头：装备
const USES = 1345; // 记忆的羽毛：有次数的道具
const MOVE = [[-1, 1], [-1, 0], [-1, -1], [0, -1], [1, -1], [1, 0], [1, 1], [0, 1]];
const checks = [];
const check = (name, passed, detail = {}) => { checks.push({ name, passed: !!passed, ...detail }); console.log(JSON.stringify({ name, passed: !!passed, ...detail })); };

function connect() {
  const ws = new WebSocket(endpoint), queue = [], listeners = new Set(), all = [];
  let sendTail = Promise.resolve();
  const client = {
    ws, queue, all, closed: false, objects: new Map(), sequence: 0,
    send(m) {
      assert.equal(new URL(ws.url).port, '8802');
      if (m.t === 'Login') assert.equal(m.account, account);
      if (m.t === 'GmCommand') assert.match(m.text, /^\/(warp|item|clearbag)( |$)/);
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
    if (m.t === 'Pets') client.pets = m;
    if (m.t === 'Inventory') client.inventory = m;
    if (m.t === 'EnterFloor') client.floor = m;
    if (m.t === 'ObjAppear') for (const o of m.objs) client.objects.set(o.id, o);
    if (m.t === 'ObjDisappear') for (const id of m.ids) client.objects.delete(id);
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

const bag = c => (c.inventory.items ?? []).filter(i => i.slot >= 9).sort((a, b) => a.slot - b.slot);
const piles = (c, id) => bag(c).filter(i => i.id === id).map(i => i.pile);
const ground = c => [...c.objects.values()].filter(o => o.name === '精灵的羽毛');

async function give(c, id, n) {
  const mark = c.sequence;
  const said = await c.gm(`/item ${id} ${n}`);
  await c.wait('Inventory', () => true, 8000, mark).catch(() => {});
  return said;
}
async function clearBag(c) {
  const mark = c.sequence;
  await c.gm('/clearbag 确定');
  await c.wait('Inventory', () => true, 8000, mark).catch(() => {});
}
async function drop(c, slot) {
  const mark = c.sequence;
  c.send({ t: 'ItemDrop', slot });
  await c.wait('Inventory', () => true, 8000, mark);
}
async function move(c, from, to) {
  const mark = c.sequence;
  c.send({ t: 'ItemMove', from, to });
  await c.wait('Inventory', () => true, 8000, mark);
}
async function pickUp(c) {
  const g = ground(c)[0];
  if (!g) return false;
  const dir = MOVE.findIndex(([dx, dy]) => c.floor.x + dx === g.x && c.floor.y + dy === g.y);
  if (dir < 0) return false;
  const mark = c.sequence;
  c.send({ t: 'PickUp', dir });
  await c.wait(['Inventory', 'ChatMsg'], () => true, 8000, mark).catch(() => {});
  await c.barrier();
  return true;
}

const c = await login();
try {
  const warpMark = c.sequence;
  await c.gm('/warp 2000 67 63');
  await c.wait('EnterFloor', m => m.floor === 2000, 12000, warpMark);
  await c.barrier();

  await clearBag(c);
  await give(c, A, 4);
  check('4 个相同道具叠成一叠', JSON.stringify(piles(c, A)) === '[4]', { piles: piles(c, A) });

  await give(c, A, 3);
  check('再给 3 个叠成 7', JSON.stringify(piles(c, A)) === '[7]', { piles: piles(c, A) });

  await give(c, A, 5);
  check('超过 9 个分成两叠（9 + 3）', JSON.stringify(piles(c, A)) === '[9,3]', { piles: piles(c, A) });

  let nine = bag(c).find(i => i.id === A && i.pile === 9), three = bag(c).find(i => i.id === A && i.pile === 3);
  await move(c, three.slot, nine.slot);
  check('拖到已满的 9 叠上不会合并（只交换）',
    JSON.stringify(piles(c, A)) === '[3,9]', { piles: piles(c, A) });

  nine = bag(c).find(i => i.id === A && i.pile === 9); three = bag(c).find(i => i.id === A && i.pile === 3);
  await move(c, nine.slot, three.slot);
  check('拖到没满的叠上会合并到 9（9 + 3，总数不变）',
    JSON.stringify(piles(c, A)) === '[9,3]' && piles(c, A).reduce((a, b) => a + b, 0) === 12, { piles: piles(c, A) });

  await give(c, EQ, 2);
  check('装备不叠（两把斧头各占一格）', JSON.stringify(piles(c, EQ)) === '[1,1]', { piles: piles(c, EQ) });

  await give(c, USES, 2);
  check('有次数的道具不叠', JSON.stringify(piles(c, USES)) === '[1,1]', { piles: piles(c, USES) });

  // 丢弃：整叠丢出去
  const before = ground(c).length;
  const stack = bag(c).find(i => i.id === A && i.pile === 9);
  await drop(c, stack.slot);
  await delay(300);
  check('丢弃后那一格清空、地上只有一堆', !bag(c).some(i => i.slot === stack.slot) && ground(c).length === before + 1,
    { slot: stack.slot, bag: piles(c, A), ground: ground(c).length });

  await pickUp(c);
  check('捡回来还是 9 个（整叠丢、整叠捡）',
    piles(c, A).reduce((a, b) => a + b, 0) === 12 && piles(c, A).includes(9) && ground(c).length === before,
    { piles: piles(c, A), ground: ground(c).length });

  // 捡起来会叠到已有的同类上
  await clearBag(c);
  await give(c, A, 4);
  await drop(c, bag(c).find(i => i.id === A).slot);
  await delay(300);
  await give(c, A, 3);
  await pickUp(c);
  check('捡起来会和背包里相同的道具叠在一起（3 + 4 = 7）', JSON.stringify(piles(c, A)) === '[7]',
    { piles: piles(c, A), ground: ground(c).length });
} catch (error) {
  check('脚本异常', false, { error: error.message });
} finally {
  await c.close();
  const failed = checks.filter(x => !x.passed);
  console.log(JSON.stringify({ checks: checks.length, failed: failed.length }));
  process.exitCode = failed.length ? 1 : 0;
}
