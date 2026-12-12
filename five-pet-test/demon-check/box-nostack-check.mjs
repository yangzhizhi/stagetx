// 隔离验证：礼盒（战斗礼盒、MM 宠物包）一盒一格、互不叠加；普通道具照旧能叠；礼盒图号各不相同。
// 只连 8802 的隔离测试服与 GM 测试号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const account = 'duotestb', character = '双宠乙';
const NORMAL = 30004, RARE = 30005, MM1 = 30003, FEATHER = 13061;
const ICON = { [MM1]: 24304, [NORMAL]: 22415, [RARE]: 24309 };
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
      if (m.t === 'GmCommand') assert.match(m.text, /^\/(warp|item|clearbag|fame)( |$)/);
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

const bag = c => (c.inventory.items ?? []).filter(i => i.slot >= 9).sort((a, b) => a.slot - b.slot);
const piles = (c, id) => bag(c).filter(i => i.id === id).map(i => i.pile);
const slots = (c, id) => bag(c).filter(i => i.id === id).map(i => i.slot);

async function give(c, id, n) {
  const mark = c.sequence;
  await c.gm(`/item ${id} ${n}`);
  await c.wait('Inventory', () => true, 8000, mark).catch(() => {});
}
async function clearBag(c) {
  const mark = c.sequence;
  await c.gm('/clearbag 确定');
  await c.wait('Inventory', () => true, 8000, mark).catch(() => {});
}
async function move(c, from, to) {
  const mark = c.sequence;
  c.send({ t: 'ItemMove', from, to });
  await c.wait('Inventory', () => true, 8000, mark);
}

const c = await login();
try {
  await clearBag(c);

  await give(c, NORMAL, 12);
  check('12 个普通战斗礼盒各占一格（不叠）',
    piles(c, NORMAL).length === 12 && piles(c, NORMAL).every(p => p === 1), { piles: piles(c, NORMAL) });

  await give(c, MM1, 3);
  check('3 个 1级MM宠物包各占一格（不叠）',
    piles(c, MM1).length === 3 && piles(c, MM1).every(p => p === 1), { piles: piles(c, MM1) });

  await give(c, RARE, 2);
  check('2 个稀有战斗礼盒各占一格（不叠）',
    piles(c, RARE).length === 2 && piles(c, RARE).every(p => p === 1), { piles: piles(c, RARE) });

  const icons = Object.fromEntries([MM1, NORMAL, RARE].map(id => [id, bag(c).find(i => i.id === id)?.image]));
  check('三种礼盒图号各不相同（MM 24304 / 普通 22415 / 稀有 24309）',
    icons[MM1] === ICON[MM1] && icons[NORMAL] === ICON[NORMAL] && icons[RARE] === ICON[RARE]
      && new Set(Object.values(icons)).size === 3, { icons });

  // 拖到另一个礼盒上：只交换，不合并
  const [a, b] = slots(c, NORMAL);
  await move(c, a, b);
  check('把普通礼盒拖到另一个普通礼盒上不会合并',
    piles(c, NORMAL).length === 12 && piles(c, NORMAL).every(p => p === 1), { piles: piles(c, NORMAL) });

  const mm = slots(c, MM1)[0], nb = slots(c, NORMAL)[0];
  await move(c, mm, nb);
  check('把 MM 包拖到战斗礼盒上只交换、两边数量不变',
    piles(c, MM1).length === 3 && piles(c, NORMAL).length === 12 && bag(c).find(i => i.slot === nb)?.id === MM1,
    { mm: piles(c, MM1), normal: piles(c, NORMAL) });

  // 普通道具照旧能叠
  await give(c, FEATHER, 4);
  check('普通道具照旧叠成一叠（羽毛 ×4）', JSON.stringify(piles(c, FEATHER)) === '[4]', { piles: piles(c, FEATHER) });

  // 开一个普通战斗礼盒
  const before = { normal: piles(c, NORMAL).length, bag: bag(c).length };
  const openSlot = slots(c, NORMAL)[0];
  let mark = c.sequence;
  c.send({ t: 'ItemUse', slot: openSlot, target: 0 });
  await c.wait('Inventory', () => true, 8000, mark);
  await c.barrier();
  const said = c.all.filter(x => x.t === 'ChatMsg' && x._seq > mark).map(x => x.text);
  check('开掉一个礼盒：那一格空掉、其余礼盒仍各占一格',
    !bag(c).some(i => i.slot === openSlot) && piles(c, NORMAL).length === before.normal - 1
      && piles(c, NORMAL).every(p => p === 1) && bag(c).length === before.bag,
    { said, normal: piles(c, NORMAL).length, bag: bag(c).length });
  check('开盒有提示', said.some(t => /打开普通战斗礼盒/.test(t)), { said });

  // 从巫女那里买：买的 MM 包也单独一格
  await c.gm('/fame 600');
  mark = c.sequence;
  await c.gm('/warp 2000 67 63');
  await c.wait('EnterFloor', m => m.floor === 2000, 12000, mark);
  const npc = await findNpc(c, '巫女');
  mark = c.sequence;
  c.send({ t: 'Talk', id: npc.id });
  await c.wait('NpcWindow', w => w.id === npc.id && w.seq === SEQ_DAILY, 12000, mark);
  mark = c.sequence;
  c.send({ t: 'NpcWindowReply', id: npc.id, seq: SEQ_DAILY, button: 0, data: '2' });
  const shop = await c.wait('ShopWindow', w => w.id === npc.id && w.mode === 'buy', 12000, mark);
  const idx = shop.items.findIndex(i => i.name === '1级MM宠物包');
  const mmBefore = piles(c, MM1).length;
  mark = c.sequence;
  c.send({ t: 'NpcWindowReply', id: npc.id, seq: SEQ_BUY, button: 0, data: `${idx + 1}|1` });
  const after = await c.wait('ShopWindow', w => w.id === npc.id && w.mode === 'buy', 12000, mark);
  await c.wait('Inventory', () => true, 12000, mark);
  check('从巫女买到的 MM 包单独一格（500 声望，不与已有的合并）',
    piles(c, MM1).length === mmBefore + 1 && piles(c, MM1).every(p => p === 1) && after.fame === 100,
    { mm: piles(c, MM1), fame: after.fame });
} catch (error) {
  check('脚本异常', false, { error: error.message });
} finally {
  await c.close();
  const failed = checks.filter(x => !x.passed);
  console.log(JSON.stringify({ checks: checks.length, failed: failed.length }));
  process.exitCode = failed.length ? 1 : 0;
}
