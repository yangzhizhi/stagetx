// 隔离验证：渔村巫女的「1级MM宠物包」改成 500 声望（不再收 50 万石币）。
// 只连 8802 的隔离测试服与 GM 测试号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const account = 'duotestb', character = '双宠乙';
const ITEM_ID = 30003, ITEM_NAME = '1级MM宠物包', FAME = 500, IMAGE = 24304;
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
      if (m.t === 'GmCommand') assert.match(m.text, /^\/(warp|fame|clearbag)( |$)/);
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

async function findNpc(c, name, ms = 8000) {
  const end = Date.now() + ms;
  for (;;) {
    const npc = [...c.objects.values()].find(o => o.name === name);
    if (npc) return npc;
    if (Date.now() > end) throw new Error(`找不到 NPC ${name}，场上：${[...c.objects.values()].map(o => o.name).join(',')}`);
    await delay(200);
  }
}

const total = (c, id) => (c.inventory.items ?? []).filter(i => i.id === id).reduce((n, i) => n + (i.pile || 1), 0);

async function openShop(c, npc) {
  let m = c.sequence;
  c.send({ t: 'Talk', id: npc.id });
  await c.wait('NpcWindow', w => w.id === npc.id && w.seq === SEQ_DAILY, 12000, m);
  m = c.sequence;
  c.send({ t: 'NpcWindowReply', id: npc.id, seq: SEQ_DAILY, button: 0, data: '2' });
  return await c.wait('ShopWindow', w => w.id === npc.id && w.mode === 'buy', 12000, m);
}

const c = await login();
try {
  let mark = c.sequence;
  await c.gm('/clearbag 确定');
  await c.wait('Inventory', () => true, 8000, mark).catch(() => {});
  console.log(JSON.stringify({ fame: await c.gm('/fame 600') }));

  mark = c.sequence;
  await c.gm('/warp 2000 67 63');
  await c.wait('EnterFloor', m => m.floor === 2000, 12000, mark);
  const npc = await findNpc(c, '巫女');
  check('渔村巫女在场', npc.name === '巫女', { id: npc.id });

  const shop = await openShop(c, npc);
  const idx = shop.items.findIndex(i => i.name === ITEM_NAME);
  const good = shop.items[idx];
  check('买清单里有1级MM宠物包', idx >= 0, { 货品数: shop.items.length, 名称: shop.items.map(i => i.name) });
  check('标价 500 声望、0 石币、图号不变', good?.fame === FAME && good?.price === 0 && good?.image === IMAGE, { item: good });
  check('其他货品不显示声望价', shop.items.filter(i => i.name !== ITEM_NAME).every(i => i.fame === -1),
    { 其他货品: shop.items.filter(i => i.name !== ITEM_NAME).map(i => [i.name, i.price, i.fame]) });
  check('窗口显示身上声望 600', shop.fame === 600, { fame: shop.fame });

  const goldBefore = c.inventory.gold ?? 0, countBefore = total(c, ITEM_ID);
  mark = c.sequence;
  c.send({ t: 'NpcWindowReply', id: npc.id, seq: SEQ_BUY, button: 0, data: `${idx + 1}|1` });
  const after = await c.wait('ShopWindow', w => w.id === npc.id && w.mode === 'buy', 12000, mark);
  await c.wait('Inventory', () => true, 12000, mark);
  const said = c.all.filter(x => x.t === 'ChatMsg' && x._seq > mark).map(x => x.text);
  check('买到了宠物包', total(c, ITEM_ID) === countBefore + 1, { before: countBefore, after: total(c, ITEM_ID) });
  check('没扣石币', (c.inventory.gold ?? 0) === goldBefore, { goldBefore, goldAfter: c.inventory.gold });
  check('扣了 500 声望（600 → 100）', after.fame === 100, { fameAfter: after.fame });
  check('有扣除声望的提示', said.some(t => /扣除声望:500/.test(t)), { said });

  // 声望不够
  console.log(JSON.stringify({ fame: await c.gm('/fame 100') }));
  const shop2 = await openShop(c, npc);
  const idx2 = shop2.items.findIndex(i => i.name === ITEM_NAME);
  const countBefore2 = total(c, ITEM_ID);
  mark = c.sequence;
  c.send({ t: 'NpcWindowReply', id: npc.id, seq: SEQ_BUY, button: 0, data: `${idx2 + 1}|1` });
  await c.wait(['NpcWindow', 'ShopWindow'], () => true, 12000, mark);
  await c.barrier();
  const shop3 = await openShop(c, npc);
  check('声望只有 100 时买不到', total(c, ITEM_ID) === countBefore2 && shop3.fame === 100,
    { before: countBefore2, after: total(c, ITEM_ID), fame: shop3.fame });

  // 刚好够
  console.log(JSON.stringify({ fame: await c.gm('/fame 500') }));
  const shop4 = await openShop(c, npc);
  const idx4 = shop4.items.findIndex(i => i.name === ITEM_NAME);
  const countBefore4 = total(c, ITEM_ID);
  mark = c.sequence;
  c.send({ t: 'NpcWindowReply', id: npc.id, seq: SEQ_BUY, button: 0, data: `${idx4 + 1}|1` });
  const after4 = await c.wait('ShopWindow', w => w.id === npc.id && w.mode === 'buy', 12000, mark);
  await c.wait('Inventory', () => true, 12000, mark);
  check('刚好 500 声望能买到并扣到 0', total(c, ITEM_ID) === countBefore4 + 1 && after4.fame === 0,
    { before: countBefore4, after: total(c, ITEM_ID), fame: after4.fame });
} catch (error) {
  check('脚本异常', false, { error: error.message });
} finally {
  await c.close();
  const failed = checks.filter(x => !x.passed);
  console.log(JSON.stringify({ checks: checks.length, failed: failed.length }));
  process.exitCode = failed.length ? 1 : 0;
}
