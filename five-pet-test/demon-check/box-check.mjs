// 隔离验证：战斗礼盒（普通 1/200、稀有 1/5000 的开盒内容与组别占比）、礼盒一盒一格不叠加、
// 79 级满灵石 MM 宠物包、5 万石币与 5/50 声望券、机暴骑乘书登出不消失。
// 只连 8802 的隔离测试服与 GM 测试号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const account = 'duotestb', character = '双宠乙';
const NORMAL = 30004, RARE = 30005, MM79 = 30009, GOLD5 = 30006, FAME5 = 30007, FAME50 = 30008, JIBAO = 20296;
const normalGroups = {
  石币: [20807, 30006, 24141],
  声望: [30007, 26095, 30008],
  经验: [24145, 20580, 1508, 20594, 2789],
  装备与宠物: [14031, 14091, 14331, 14391, 14631, 14691, 15231, 15291, 16431, 16491, 16731, 16791, 17051, 17151, 17551, 17651, 30003],
};
const rareGroups = {
  骑乘书: [26000, 26001, 26002, 26003, 26004, 26005, 26006, 26007, 26008, 26009, 26010, 26011, 26012, 26013, 26014, 26015, 26017, 26019, 26020, 20296],
  满级MM: [30009],
  宠物盒: [25803, 25805, 25806, 25807, 25808, 25828, 25836, 25844, 25812, 25823, 25826, 25829, 25820],
};
const groupOf = (groups, id) => Object.keys(groups).find(k => groups[k].includes(id)) ?? '';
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
const totals = items => { const m = new Map(); for (const i of items) m.set(i.id, (m.get(i.id) ?? 0) + i.pile); return m; };
const textsSince = (c, mark) => c.all.filter(m => m.t === 'ChatMsg' && m._seq > mark).map(m => m.text);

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
async function use(c, slot) {
  const mark = c.sequence;
  c.send({ t: 'ItemUse', slot, target: 0 });
  await c.wait(['Inventory', 'ChatMsg'], () => true, 8000, mark).catch(() => {});
  await c.barrier();
  return textsSince(c, mark);
}
// 开一次礼盒：回传开出来的道具编号（背包里总数多出来的那一件）
async function openBox(c, boxID) {
  const before = totals(bag(c)), slot = bag(c).find(i => i.id === boxID)?.slot;
  assert.ok(slot !== undefined, '背包里应有礼盒');
  const said = await use(c, slot);
  const after = totals(bag(c));
  let prize = 0;
  for (const [id, n] of after) if (id !== boxID && n > (before.get(id) ?? 0)) prize = id;
  return { prize, boxLeft: after.get(boxID) ?? 0, boxBefore: before.get(boxID) ?? 0, said };
}

let c = await login();
try {
  const warpMark = c.sequence;
  await c.gm('/warp 2000 67 63');
  await c.wait('EnterFloor', m => m.floor === 2000, 12000, warpMark);
  await c.barrier();

  // ---------- 普通盒 ----------
  await clearBag(c);
  await give(c, NORMAL, 12);
  check('普通礼盒 12 个各占一格（不叠）', piles(c, NORMAL).length === 12 && piles(c, NORMAL).every(p => p === 1), { piles: piles(c, NORMAL) });

  const stat = { 石币: 0, 声望: 0, 经验: 0, 装备与宠物: 0 };
  const wrong = [], opened = [], said = [];
  let boxOk = true;
  for (let i = 0; i < 300; i++) {
    if (!bag(c).some(x => x.id === NORMAL) || bag(c).length > 40) { await clearBag(c); await give(c, NORMAL, 9); }
    const r = await openBox(c, NORMAL);
    if (r.boxBefore - r.boxLeft !== 1) boxOk = false;
    const g = groupOf(normalGroups, r.prize);
    if (!g) wrong.push(r.prize); else stat[g]++;
    if (i < 3) opened.push(r.prize), said.push(r.said.join(' | '));
  }
  check('开 300 次普通盒：每次正好用掉一个礼盒', boxOk);
  check('开出来的东西都在普通盒表里', wrong.length === 0, { wrong });
  check('普通盒各组占比接近 30/30/30/10', stat.石币 >= 45 && stat.石币 <= 135 && stat.声望 >= 45 && stat.声望 <= 135 &&
    stat.经验 >= 45 && stat.经验 <= 135 && stat.装备与宠物 >= 15 && stat.装备与宠物 <= 45, { stat, 头三次: opened, 提示: said });

  // ---------- 稀有盒 ----------
  await clearBag(c);
  const rstat = { 骑乘书: 0, 满级MM: 0, 宠物盒: 0 };
  const rwrong = [], rsaid = [];
  for (let i = 0; i < 60; i++) {
    if (!bag(c).some(x => x.id === RARE) || bag(c).length > 40) { await clearBag(c); await give(c, RARE, 9); }
    const r = await openBox(c, RARE);
    const g = groupOf(rareGroups, r.prize);
    if (!g) rwrong.push(r.prize); else rstat[g]++;
    if (i < 3) rsaid.push(r.said.join(' | '));
  }
  check('开 60 次稀有盒：开出来的东西都在稀有盒表里', rwrong.length === 0, { rwrong });
  check('稀有盒各组占比接近 80/5/15', rstat.骑乘书 >= 36 && rstat.骑乘书 <= 60 && rstat.满级MM <= 8 && rstat.宠物盒 >= 3 && rstat.宠物盒 <= 18,
    { rstat, 提示: rsaid });

  // ---------- 79 级满灵石 MM 宠物包 ----------
  await clearBag(c);
  const petsBefore = (c.pets.pets ?? []).length;
  await give(c, MM79, 1);
  const mm = await use(c, bag(c).find(i => i.id === MM79).slot);
  const pets = c.pets.pets ?? [];
  const mare = pets.find(p => p.ext?.enemyId === 33001);
  check('79 级 MM 宠物包开出一只 79 级的玛蕾菲雅', !!mare && mare.level === 79 && mare.name === '玛蕾菲雅',
    { 新增宠物: pets.length - petsBefore, level: mare?.level, enemyId: mare?.ext?.enemyId, 提示: mm });
  check('开出来的 MM 包用掉后背包里没有了', !bag(c).some(i => i.id === MM79));

  // ---------- 5 万石币、5 / 50 声望券 ----------
  await clearBag(c);
  await give(c, GOLD5, 1);
  const gold0 = c.inventory.gold;
  await use(c, bag(c).find(i => i.id === GOLD5).slot);
  check('5 万石币用掉后石币 +50000', c.inventory.gold - gold0 === 50000, { before: gold0, after: c.inventory.gold });

  await give(c, FAME5, 1);
  const fame5 = await use(c, bag(c).find(i => i.id === FAME5).slot);
  await give(c, FAME50, 1);
  const fame50 = await use(c, bag(c).find(i => i.id === FAME50).slot);
  check('5 声望卷、50 声望卷各加对应的声望', fame5.some(t => t.includes('声望点数提升5')) && fame50.some(t => t.includes('声望点数提升50')),
    { fame5: fame5.join(' | '), fame50: fame50.join(' | ') });

  // ---------- 机暴骑乘书：登出不消失、带着也能回记录点 ----------
  await clearBag(c);
  await give(c, JIBAO, 1);
  const homeMark = c.sequence;
  c.send({ t: 'ReturnHome' });
  await c.wait(['EnterFloor', 'ChatMsg'], () => true, 8000, homeMark).catch(() => {});
  await c.barrier();
  check('带着机暴骑乘书能回记录点', !textsSince(c, homeMark).some(t => t.includes('无法回纪录点')), { 说: textsSince(c, homeMark) });
  await delay(300);
  c.send({ t: 'Logout' });
  await delay(500);
  await c.close();

  c = await login();
  check('登出再登入后机暴骑乘书还在背包里', piles(c, JIBAO).length === 1, { bag: bag(c).map(i => `${i.id}×${i.pile}`) });
} catch (error) {
  check('脚本异常', false, { error: error.message });
} finally {
  await c.close();
  const failed = checks.filter(x => !x.passed);
  console.log(JSON.stringify({ checks: checks.length, failed: failed.length }));
  process.exitCode = failed.length ? 1 : 0;
}
