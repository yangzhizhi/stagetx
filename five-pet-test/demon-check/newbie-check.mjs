// 隔离验证：新人使者发新人礼包（免气枪、50 万石币、对应颜色的可骑老虎、5 个人龙礼盒），以及礼盒开出的人龙。
// 只连 8802 的隔离测试服，用新注册的测试账号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const password = createHash('md5').update('NewbieCheck42!').digest('hex');
const secret = createHash('md5').update('NewbieSecret42').digest('hex');
const GUN = 24137, BOX = 30002;
const BTN_YES = 4, BTN_YESNO = 12;
const DRAGONS = ['邦奇诺', '扬奇洛斯', '利则诺顿', '邦浦洛斯', '布鲁顿'];
const runId = String(Date.now()).slice(-4);
const checks = [];
const check = (name, passed, detail = {}) => { checks.push({ name, passed: !!passed, ...detail }); console.log(JSON.stringify({ name, passed: !!passed, ...detail })); };

function connect() {
  const ws = new WebSocket(endpoint), queue = [], listeners = new Set();
  let sendTail = Promise.resolve();
  const client = {
    ws, queue, closed: false, objects: new Map(), sequence: 0, pets: null, inventory: null,
    send(m) {
      assert.equal(new URL(ws.url).port, '8802');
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
    if (m.t === 'ObjAppear') for (const o of m.objs) client.objects.set(o.id, o);
    queue.push(m); for (const test of listeners) test();
  });
  ws.addEventListener('close', () => { client.closed = true; clearInterval(client.beat); for (const test of listeners) test(); });
  client.beat = setInterval(() => { if (ws.readyState === WebSocket.OPEN) client.send({ t: 'ClientBeat', seq: Date.now() }); }, 5000);
  return client;
}

async function auth(c, account) {
  await c.wait('Hello');
  let mark = c.sequence;
  c.send({ t: 'Register', account, password, secret });
  let res = await c.wait('AuthResult', () => true, 12000, mark);
  if (!res.ok) { // 跑第二遍时账号已经在了
    assert.match(res.message, /已存在/, res.message);
    mark = c.sequence;
    c.send({ t: 'Login', account, password });
    res = await c.wait('AuthResult', () => true, 12000, mark);
  }
  assert.equal(res.ok, true, res.message);
  await c.wait('ServerList');
  mark = c.sequence;
  c.send({ t: 'SelectLine', id: 1 });
  await c.wait('LineSelected', () => true, 12000, mark);
}

async function charList(c) {
  const mark = c.sequence;
  c.send({ t: 'CharList' });
  return c.wait('CharListResult', () => true, 12000, mark);
}

async function ensureChar(c, name, tc) {
  for (;;) {
    const list = await charList(c);
    const mine = list.chars.find(x => x.name === name);
    if (mine) return mine.id;
    if (list.chars.length < list.maxChars) break;
    const mark = c.sequence;
    c.send({ t: 'CharDelete', id: list.chars[0].id });
    await c.wait('CharListResult', () => true, 12000, mark);
  }
  const mark = c.sequence;
  c.send({ t: 'CharCreate', name, sprite: tc.sprite, face: tc.face, vital: 5, str: 5, tgh: 5, dex: 5, earth: 10, water: 0, fire: 0, wind: 0, hometown: tc.hometown });
  const res = await c.wait('CharCreateResult', () => true, 12000, mark);
  assert.equal(res.ok, true, res.message);
  return res.id;
}

async function findNpc(c, name, ms = 8000) {
  const end = Date.now() + ms;
  for (;;) {
    const npc = [...c.objects.values()].find(o => o.name === name);
    if (npc) return npc;
    if (Date.now() > end) throw new Error(`找不到 NPC ${name}，场上：${[...c.objects.values()].map(o => o.name).join(',')}`);
    await delay(200);
  }
}

async function runCase(tc) {
  const c = connect();
  const tag = tc.name;
  try {
    await auth(c, tc.account);
    const id = await ensureChar(c, `${tc.name}${runId}`, tc);
    const mark0 = c.sequence;
    c.send({ t: 'CharEnter', id });
    const floor = await c.wait('EnterFloor', () => true, 12000, mark0);
    await c.wait('Pets', () => true, 12000, mark0);
    await c.wait('Inventory', () => true, 12000, mark0);
    c.send({ t: 'StayEncount', on: false }); c.send({ t: 'AutoBattle', on: false });
    await c.barrier();
    check(`${tag} 出生在 ${tc.floor}`, floor.floor === tc.floor, { floor: floor.floor, x: floor.x, y: floor.y });

    const npc = await findNpc(c, '新人使者');
    check(`${tag} 出生点旁就有新人使者`, Math.abs(npc.x - floor.x) <= 2 && Math.abs(npc.y - floor.y) <= 2, { npc: { x: npc.x, y: npc.y }, spawn: { x: floor.x, y: floor.y } });

    let mark = c.sequence;
    c.send({ t: 'Talk', id: npc.id });
    const ask = await c.wait('NpcWindow', w => w.id === npc.id, 12000, mark);
    check(`${tag} 询问是否领取`, ask.seq === 2 && ask.buttons === BTN_YESNO, { seq: ask.seq, buttons: ask.buttons, text: ask.text });

    mark = c.sequence;
    c.send({ t: 'NpcWindowReply', id: npc.id, seq: ask.seq, button: BTN_YES, data: '' });
    const done = await c.wait('NpcWindow', w => w.id === npc.id, 12000, mark);
    await c.wait('Inventory', () => true, 12000, mark);
    await c.wait('Pets', () => true, 12000, mark);
    check(`${tag} 领到礼包`, done.seq === 1 && done.buttons === 1, { text: done.text });

    const gold = c.inventory.gold;
    const gun = c.inventory.items.find(i => i.id === GUN);
    const box = c.inventory.items.find(i => i.id === BOX);
    check(`${tag} 拿到 50 万石币`, gold === 500000, { gold });
    check(`${tag} 拿到免气枪`, !!gun && gun.name.includes('恩惠lv2之枪'), { gun: gun && { name: gun.name, slot: gun.slot } });
    check(`${tag} 拿到 5 个人龙礼盒`, !!box && box.pile === 5, { box: box && { name: box.name, pile: box.pile, memo: box.memo } });

    const pet = c.pets.pets[0];
    check(`${tag} 拿到一只新手老虎`, c.pets.pets.filter(Boolean).length === 1 && !!pet && pet.name.includes('新手'), { pet: pet && { name: pet.name, sprite: pet.sprite, level: pet.level } });
    check(`${tag} 的老虎拿到就能骑`, !!pet && pet.rideable === true && pet.rideInfo === 'ok' && pet.loyalty >= 100, { rideable: pet?.rideable, rideInfo: pet?.rideInfo, loyalty: pet?.loyalty });

    mark = c.sequence;
    c.send({ t: 'PetRide', slot: 0 });
    const rode = await c.wait('Pets', () => true, 12000, mark);
    check(`${tag} 真的骑上去了`, rode.ride === 0, { ride: rode.ride });

    for (let i = 0; i < 5; i++) {
      const slot = c.inventory.items.find(x => x.id === BOX)?.slot;
      if (slot === undefined) { check(`${tag} 第 ${i + 1} 个礼盒还在`, false, {}); break; }
      mark = c.sequence;
      c.send({ t: 'ItemUse', slot, target: 0 });
      await c.wait('Pets', () => true, 12000, mark);
      await c.wait('Inventory', () => true, 12000, mark);
    }
    const names = c.pets.pets.filter(Boolean).map(p => p.name);
    check(`${tag} 5 个礼盒开出 5 只人龙`, names.filter(n => DRAGONS.includes(n)).length === 5 && names.length === 6, { names });
    check(`${tag} 开出的都是普通人龙`, names.every(n => n.includes('新手') || DRAGONS.includes(n)), { names });

    mark = c.sequence;
    c.send({ t: 'Talk', id: npc.id });
    const again = await c.wait('NpcWindow', w => w.id === npc.id, 12000, mark);
    check(`${tag} 只能领一次`, again.seq === 1 && again.text.includes('已经领过'), { text: again.text });
    return { name: tag, sprite: tc.sprite, tiger: pet?.sprite, tigerName: pet?.name };
  } catch (error) {
    check(`${tag} 脚本异常`, false, { error: error.message });
    return null;
  } finally {
    await c.close();
  }
}

const tigers = [];
for (const tc of [
  { account: 'newbiechk1', name: '新人甲', sprite: 100000, face: 30000, hometown: 0, floor: 1006 },
  { account: 'newbiechk2', name: '新人乙', sprite: 100005, face: 30025, hometown: 1, floor: 2006 },
]) {
  const r = await runCase(tc);
  if (r) tigers.push(r);
}
check('不同颜色的人物拿到不同颜色的老虎', tigers.length === 2 && tigers[0].tiger !== tigers[1].tiger, { tigers });
const failed = checks.filter(x => !x.passed);
console.log(JSON.stringify({ checks: checks.length, failed: failed.length }));
process.exitCode = failed.length ? 1 : 0;
