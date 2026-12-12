// 隔离验证：渔村（2000）巫女的货品清单里新增的「1级MM宠物包」（50 万石币）能否买到，
// 打开后是不是一只 1 级、没喂过零食的玛蕾菲雅。
// 只连 8802 的隔离测试服与 GM 测试号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const account = 'duotestb', character = '双宠乙';
const ITEM_ID = 30003, ITEM_NAME = '1级MM宠物包', PRICE = 500000, IMAGE = 24304;
const SEQ_DAILY = 247, SEQ_BUY = 242;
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
      if (m.t === 'GmCommand') assert.match(m.text, /^\/(warp|gold|petdel)( |$)/);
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

async function findNpc(c, name, ms = 8000) {
  const end = Date.now() + ms;
  for (;;) {
    const npc = [...c.objects.values()].find(o => o.name === name);
    if (npc) return npc;
    if (Date.now() > end) throw new Error(`找不到 NPC ${name}，场上：${[...c.objects.values()].map(o => o.name).join(',')}`);
    await delay(200);
  }
}

const c = await login();
try {
  console.log(JSON.stringify({ gold: await c.gm('/gold 2000000') }));

  // 宠物栏留一格空位
  while ((c.pets.pets ?? []).length >= 24) {
    const last = c.pets.pets.reduce((a, b) => (a.slot > b.slot ? a : b));
    console.log(JSON.stringify({ free: await c.gm(`/petdel ${last.slot}`) }));
    await c.wait('Pets', () => true, 12000, c.sequence);
    await c.barrier();
  }
  const before = new Set((c.pets.pets ?? []).map(p => p.slot));

  let mark = c.sequence;
  await c.gm('/warp 2000 67 63');
  await c.wait('EnterFloor', m => m.floor === 2000, 12000, mark);
  const npc = await findNpc(c, '巫女');
  check('渔村巫女在场', npc.name === '巫女', { id: npc.id });

  let m = c.sequence;
  c.send({ t: 'Talk', id: npc.id });
  await c.wait('NpcWindow', w => w.id === npc.id && w.seq === SEQ_DAILY, 12000, m);

  m = c.sequence;
  c.send({ t: 'NpcWindowReply', id: npc.id, seq: SEQ_DAILY, button: 0, data: '2' });
  const shop = await c.wait('ShopWindow', w => w.id === npc.id && w.mode === 'buy', 12000, m);
  const idx = shop.items.findIndex(i => i.name === ITEM_NAME);
  const good = shop.items[idx];
  check('买清单里有1级MM宠物包', idx >= 0, { 货品数: shop.items.length, 名称: shop.items.map(i => i.name) });
  check('价格 50 万、图号正确', good?.price === PRICE && good?.image === IMAGE, { item: good });

  const goldBefore = c.inventory.gold ?? 0;
  m = c.sequence;
  c.send({ t: 'NpcWindowReply', id: npc.id, seq: SEQ_BUY, button: 0, data: `${idx + 1}|1` });
  await c.wait('ShopWindow', w => w.id === npc.id && w.mode === 'buy', 12000, m);
  await c.wait('Inventory', () => true, 12000, m);
  const bought = c.inventory.items.find(i => i.id === ITEM_ID);
  check('买到了道具并扣了 50 万石币', !!bought && c.inventory.gold === goldBefore - PRICE,
    { bought, goldBefore, goldAfter: c.inventory.gold });

  const useMark = c.sequence;
  c.send({ t: 'ItemUse', slot: bought.slot, target: 0 });
  const pets = await c.wait('Pets', () => true, 12000, useMark);
  await c.wait('Inventory', () => true, 12000, useMark);
  const fresh = pets.pets.filter(p => !before.has(p.slot));
  const said = c.all.filter(x => x.t === 'ChatMsg' && x._seq > useMark).map(x => x.text);
  check('打开后得到一只新宠物', fresh.length === 1, { fresh, said });
  const pet = fresh[0] ?? {};
  check('是 1 级的玛蕾菲雅', pet.name === '玛蕾菲雅' && pet.level === 1,
    { name: pet.name, level: pet.level, exp: pet.exp, sprite: pet.sprite, hp: pet.hp, maxHp: pet.maxHp, atk: pet.atk, def: pet.def, agi: pet.agi, loyalty: pet.loyalty, ext: pet.ext });
  check('没喂过零食（忠诚度变动值 vai 是 0）', pet.ext?.vai === 0, { vai: pet.ext?.vai, loyalty: pet.loyalty });
  check('道具用掉了', !c.inventory.items.some(i => i.id === ITEM_ID), { items: c.inventory.items.map(i => i.id) });
} catch (error) {
  check('脚本异常', false, { error: error.message });
} finally {
  await c.close();
  const failed = checks.filter(x => !x.passed);
  console.log(JSON.stringify({ checks: checks.length, failed: failed.length }));
  process.exitCode = failed.length ? 1 : 0;
}
