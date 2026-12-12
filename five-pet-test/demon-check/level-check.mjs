// 隔离验证：别人身上的等级与转生次数（滑鼠停着时显示的等级、名字的颜色）。
// 只连 8802 的隔离测试服与 GM 测试号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const PASSWORD = createHash('md5').update('DuoTestOnly42!').digest('hex');
const ACCOUNTS = { duotesta: '双宠甲', duotestb: '双宠乙' };

function connect(account) {
  const ws = new WebSocket(endpoint), queue = [], listeners = new Set(), all = [];
  let sendTail = Promise.resolve();
  const client = {
    ws, queue, all, closed: false, objects: new Map(), sequence: 0, status: null, charId: 0,
    send(m) {
      assert.equal(new URL(ws.url).port, '8802');
      if (m.t === 'Login') assert.ok(ACCOUNTS[m.account], `不认识的账号 ${m.account}`);
      if (m.t === 'GmCommand') assert.match(m.text, /^\/(warp|noenc|lv|trans)( |$)/);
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
    if (m.t === 'Status') client.status = m;
    if (m.t === 'ObjAppear') for (const o of m.objs) client.objects.set(o.id, o);
    if (m.t === 'ObjDisappear') for (const id of m.ids) client.objects.delete(id);
    if (m.t === 'ObjLevel') { const o = client.objects.get(m.id); if (o) { o.level = m.level; o.trans = m.trans; } }
    all.push(m); queue.push(m); for (const test of listeners) test();
  });
  ws.addEventListener('close', () => { client.closed = true; clearInterval(client.beat); for (const test of listeners) test(); });
  client.beat = setInterval(() => { if (ws.readyState === WebSocket.OPEN) client.send({ t: 'ClientBeat', seq: Date.now() }); }, 5000);
  return client;
}

async function login(account) {
  const c = connect(account); await c.wait('Hello');
  c.send({ t: 'Login', account, password: PASSWORD });
  const auth = await c.wait('AuthResult'); assert.equal(auth.ok, true, auth.message);
  await c.wait('ServerList'); c.send({ t: 'SelectLine', id: 1 }); await c.wait('LineSelected');
  c.send({ t: 'CharList' }); const list = await c.wait('CharListResult');
  const char = list.chars.find(x => x.name === ACCOUNTS[account]); assert.ok(char, `需要已有的测试角色 ${ACCOUNTS[account]}`);
  c.charId = char.id;
  c.send({ t: 'CharEnter', id: char.id });
  await c.wait('EnterFloor'); await c.wait('Status'); await c.wait('Pets'); await c.wait('Inventory'); await c.wait('GmMenu');
  c.send({ t: 'StayEncount', on: false }); c.send({ t: 'AutoBattle', on: false });
  await c.barrier();
  return c;
}

const rows = [];
const note = (what, ok, detail) => { rows.push({ what, ok, detail }); console.log(JSON.stringify({ what, ok, detail })); };

const a = await login('duotesta'), b = await login('duotestb');
try {
  await a.gm('/noenc'); await b.gm('/noenc');
  let mark = a.sequence;
  await a.gm('/warp 2000 67 63'); await a.wait('EnterFloor', m => m.floor === 2000, 12000, mark);
  mark = b.sequence;
  await b.gm('/warp 2000 68 63'); await b.wait('EnterFloor', m => m.floor === 2000, 12000, mark);
  await a.barrier(); await b.barrier();

  // 1. 出现时带的是角色真实的等级与转生次数
  const seenByB = b.objects.get(a.charId), seenByA = a.objects.get(b.charId);
  note('B 看到 A 的 ObjAppear', !!seenByB, seenByB ? `level=${seenByB.level} trans=${seenByB.trans}` : '没收到');
  note('A 看到 B 的 ObjAppear', !!seenByA, seenByA ? `level=${seenByA.level} trans=${seenByA.trans}` : '没收到');
  note('A 的等级与 B 看到的一致', seenByB?.level === a.status.level, `自己 ${a.status.level} / 别人看到 ${seenByB?.level}`);
  note('B 的等级与 A 看到的一致', seenByA?.level === b.status.level, `自己 ${b.status.level} / 别人看到 ${seenByA?.level}`);
  note('转生次数一致', seenByB?.trans === a.status.trans && seenByA?.trans === b.status.trans, `A ${a.status.trans} / B ${b.status.trans}`);

  // 2. 升级后别人收到 ObjLevel
  mark = b.sequence;
  await a.gm('/lv 55');
  const lv = await b.wait('ObjLevel', m => m.id === a.charId, 12000, mark);
  note('A /lv 55 → B 收到 ObjLevel', lv.level === 55, `level=${lv.level} trans=${lv.trans}`);

  // 3. 转生次数变了别人也收到
  mark = b.sequence;
  await a.gm('/trans 3');
  const tr = await b.wait('ObjLevel', m => m.id === a.charId, 12000, mark);
  note('A /trans 3 → B 收到 ObjLevel', tr.trans === 3 && tr.level === 55, `level=${tr.level} trans=${tr.trans}`);
  await a.wait('Status', m => m.trans === 3, 12000);
  note('A 自己的 Status 也变成 3 转', a.status.trans === 3, `trans=${a.status.trans}`);

  // 4. 走开再回来：重新出现时带的是新值
  mark = b.sequence;
  await a.gm('/warp 2000 90 90'); await a.wait('EnterFloor', m => m.floor === 2000, 12000, mark);
  mark = b.sequence;
  await a.gm('/warp 2000 67 63'); await a.wait('EnterFloor', m => m.floor === 2000, 12000, mark);
  await b.barrier();
  const again = b.objects.get(a.charId);
  note('A 走开再回来后 B 看到的还是新值', again?.level === 55 && again?.trans === 3, again ? `level=${again.level} trans=${again.trans}` : '没收到');
} catch (error) {
  note('异常', false, error.message);
} finally {
  await a.close(); await b.close();
}
console.log('--- 汇总 ---');
for (const r of rows) console.log(`${r.ok ? 'OK  ' : 'FAIL'} ${r.what}：${r.detail}`);
process.exit(rows.every(r => r.ok) ? 0 : 1);
