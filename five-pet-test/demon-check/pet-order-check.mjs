// 隔离验证：宠物按「最近一次拿到的时间」倒排（服务端给每只宠物记 got，客户端按 got 倒排、同时间按格位）。
// 只连 8802 的隔离测试服与 GM 测试号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const account = 'duotestb', character = '双宠乙';
const PASSWORD = createHash('md5').update('DuoTestOnly42!').digest('hex');

function connect() {
  const ws = new WebSocket(endpoint), queue = [], listeners = new Set();
  let sendTail = Promise.resolve();
  const client = {
    ws, queue, closed: false, sequence: 0, pets: [],
    send(m) {
      assert.equal(new URL(ws.url).port, '8802');
      if (m.t === 'Login') assert.equal(m.account, account);
      if (m.t === 'GmCommand') assert.match(m.text, /^\/(pet|noenc)( |$)/);
      sendTail = sendTail.then(async () => { await delay(40); if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(m)); });
      return sendTail;
    },
    wait(type, pred = () => true, ms = 12000, after = 0) {
      return new Promise((resolve, reject) => {
        const finish = (err, m) => { clearTimeout(timer); listeners.delete(test); err ? reject(err) : resolve(m); };
        const timer = setTimeout(() => finish(new Error(`timeout ${type}: ${JSON.stringify(queue.slice(-3))}`)), ms);
        const test = () => {
          const i = queue.findIndex(m => m.t === type && m._seq > after && pred(m));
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
      if (!client.closed) { ws.close(); await new Promise(r => ws.addEventListener('close', r, { once: true })); }
    },
  };
  ws.addEventListener('message', event => {
    const m = fillDefaults(JSON.parse(String(event.data)));
    Object.defineProperty(m, '_seq', { value: ++client.sequence });
    if (m.t === 'Pets') client.pets = m.pets;
    queue.push(m); for (const t of listeners) t();
  });
  ws.addEventListener('close', () => { client.closed = true; clearInterval(client.beat); for (const t of listeners) t(); });
  client.beat = setInterval(() => { if (ws.readyState === WebSocket.OPEN) client.send({ t: 'ClientBeat', seq: Date.now() }); }, 5000);
  return client;
}

async function login() {
  const c = connect(); await c.wait('Hello');
  c.send({ t: 'Login', account, password: PASSWORD });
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

// 客户端 pets.ts 的排序：got 倒排，同时间按格位
const order = (pets) => [...pets].filter(p => p.slot >= 0 && p.slot < 24).sort((a, b) => (b.got - a.got) || (a.slot - b.slot));

const rows = [];
const note = (what, ok, detail) => { rows.push({ what, ok, detail }); console.log(JSON.stringify({ what, ok, detail })); };

let c = await login();
try {
  await c.gm('/noenc');
  const before = c.pets.map(p => ({ slot: p.slot, name: p.name, got: p.got }));
  note('旧宠物没有时间戳（got=0）', before.every(p => p.got === 0), `${before.length} 只，got 全为 ${before[0]?.got}`);

  const marks = [];
  for (const [enemy, lv] of [[1, 5], [2, 5]]) {
    const mark = c.sequence;
    const said = await c.gm(`/pet ${enemy} ${lv}`);
    const pets = await c.wait('Pets', () => true, 12000, mark);
    const fresh = pets.pets.filter(p => p.got > 0);
    marks.push({ said, got: fresh.map(p => p.got), newest: fresh.sort((a, b) => b.got - a.got)[0] });
    await delay(1200); // 让两只的毫秒数不同
  }
  const first = marks[0], second = marks[1];
  note('第一只新宠物有时间戳', first.got.length === 1, `${first.said}；got=${first.got.join(',')}`);
  note('第二只新宠物也有，第二只更晚', second.got.length === 2 && second.newest.got > first.newest.got, `${second.said}；got=${second.got.join(',')}`);

  const sorted = order(c.pets);
  const head = sorted.slice(0, 3).map(p => `${p.name}(格${p.slot + 1},got=${p.got})`);
  note('客户端排序：最新拿到的排第一', sorted[0].got === second.newest.got && sorted[1].got === first.newest.got,
    `前三：${head.join(' → ')}`);
  note('没时间戳的旧宠物按格位排在后面', sorted.slice(2).every((p, i, arr) => p.got === 0 && (i === 0 || p.slot > arr[i - 1].slot)),
    `后面 ${sorted.length - 2} 只，got=0 且格位递增`);

  const snapshot = c.pets.map(p => ({ slot: p.slot, got: p.got }));
  await c.close();
  await delay(1500);
  c = await login();
  const again = c.pets.map(p => ({ slot: p.slot, got: p.got }));
  note('重新登入后时间戳还在（已存档）', JSON.stringify(again) === JSON.stringify(snapshot), `登入前 ${snapshot.filter(p => p.got > 0).length} 只有时间戳，登入后 ${again.filter(p => p.got > 0).length} 只`);
} catch (error) {
  note('异常', false, error.message);
} finally {
  await c.close();
}
console.log('--- 汇总 ---');
for (const r of rows) console.log(`${r.ok ? 'OK  ' : 'FAIL'} ${r.what}：${r.detail}`);
process.exit(rows.every(r => r.ok) ? 0 : 1);
