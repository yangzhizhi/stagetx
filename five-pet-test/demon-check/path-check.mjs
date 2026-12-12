// 隔离验证：自动寻路（PathReq → PathReply → 照着路线一步步走）。
// 只连 8802 的隔离测试服与 GM 测试号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const account = 'duotestb', character = '双宠乙';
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
      if (m.t === 'GmCommand') assert.match(m.text, /^\/(warp|noenc|event)( |$)/);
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
    if (m.t === 'EnterFloor') { client.floor = m; client.pos = { floor: m.floor, x: m.x, y: m.y }; }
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

async function ask(c, seq, quest, floor = 0, x = 0, y = 0) {
  const mark = c.sequence;
  c.send({ t: 'PathReq', seq, quest, floor, x, y });
  return c.wait('PathReply', m => m.seq === seq, 15000, mark);
}

// 照着路线走：每一步都等服务端处理完（Ping/Pong 屏障），被纠正（PosCorrect）就记下来
async function walk(c, legs) {
  let { floor, x, y } = c.pos;
  const problems = [];
  let steps = 0, warps = 0;
  for (let i = 0; i < legs.length; i++) {
    if (legs[i].floor !== floor) { problems.push(`第 ${i} 段从楼层 ${legs[i].floor} 开始，但人在 ${floor}`); break; }
    for (let j = 0; j < legs[i].dirs.length; j++) {
      const mark = c.sequence, d = legs[i].dirs[j];
      c.send({ t: 'Move', x, y, dir: d });
      await delay(130);
      await c.barrier();
      const news = c.all.filter(m => m._seq > mark);
      if (news.some(m => m.t === 'PosCorrect')) { problems.push(`第 ${i} 段第 ${j} 步被服务端纠正`); return { floor, x, y, steps, warps, problems }; }
      x += MOVE[d][0]; y += MOVE[d][1]; steps++;
      c.pos = { floor, x, y };
      const enter = news.find(m => m.t === 'EnterFloor');
      if (enter) { floor = enter.floor; x = enter.x; y = enter.y; warps++; c.pos = { floor, x, y }; }
    }
  }
  return { floor, x, y, steps, warps, problems };
}

const c = await login();
try {
  const said = await c.gm('/noenc');
  check('关掉遇敌', /不会遇敌/.test(said), { said });
  // 先传到一个别的楼层，让下面的任务真的跨楼层走
  const w0 = c.sequence;
  await c.gm('/warp 2000 67 63');
  await c.wait('EnterFloor', m => m.floor === 2000, 12000, w0);
  await c.barrier();
  const from = { ...c.pos };

  // 1. 走到任务 2（日美子）的 NPC 旁边：跨楼层
  const r1 = await ask(c, 11, 2);
  check('任务 2 的寻路请求成功回话', r1.ok && r1.name !== '' && r1.legs.length > 0, { ok: r1.ok, why: r1.why, name: r1.name, legs: r1.legs.length });
  if (r1.ok) {
    check('第一段从现在这一层开始', r1.legs[0].floor === from.floor, { from: from.floor, first: r1.legs[0].floor });
    const w = await walk(c, r1.legs);
    check('照路线走完全程没被纠正、到了 NPC 旁边', w.problems.length === 0 && w.floor === r1.floor && Math.max(Math.abs(w.x - r1.x), Math.abs(w.y - r1.y)) === 1,
      { ...w, target: { floor: r1.floor, x: r1.x, y: r1.y, name: r1.name } });
    check('路线里的传送次数与段数对得上', w.warps === r1.legs.length - 1, { warps: w.warps, legs: r1.legs.length });
    const npc = [...c.objects.values()].find(o => o.name === r1.name && o.x === r1.x && o.y === r1.y);
    check('身边看得见那个 NPC', !!npc, { name: r1.name });
  }

  // 1b. 另一个任务（老人萨顿，在 1112 层）：这次一定要跨楼层
  const r1b = await ask(c, 16, 13);
  check('任务 13 的寻路请求成功回话', r1b.ok && r1b.legs.length > 1, { ok: r1b.ok, why: r1b.why, name: r1b.name, legs: r1b.legs.length });
  if (r1b.ok) {
    const w = await walk(c, r1b.legs);
    check('照路线跨楼层走到老人萨顿旁边', w.problems.length === 0 && w.warps === r1b.legs.length - 1 && w.floor === r1b.floor && Math.max(Math.abs(w.x - r1b.x), Math.abs(w.y - r1b.y)) === 1,
      { ...w, target: { floor: r1b.floor, x: r1b.x, y: r1b.y, name: r1b.name } });
  }

  // 2. 走不到的任务（尼克斯民房）回 why
  const r2 = await ask(c, 12, 91);
  check('走不到的任务回走不到的原因', !r2.ok && /走不到/.test(r2.why), { ok: r2.ok, why: r2.why });

  // 2b. 路上有战斗 NPC 挡着的（事件 3）说是谁挡着
  const r2b = await ask(c, 15, 3);
  check('被战斗 NPC 挡住时说是谁挡着', !r2b.ok && /战斗 NPC/.test(r2b.why), { ok: r2b.ok, why: r2b.why });

  // 3. 没有这一层楼
  const r3 = await ask(c, 13, 0, 999999, 10, 10);
  check('没有这一层楼时回原因', !r3.ok && r3.why !== '', { ok: r3.ok, why: r3.why });

  // 4. 走到指定的一格（同一层）
  const wmark = c.sequence;
  await c.gm('/warp 1000 50 117');
  await c.wait('EnterFloor', m => m.floor === 1000, 12000, wmark);
  await c.barrier();
  const r4 = await ask(c, 14, 0, 1000, 56, 123);
  check('指定座标的寻路成功回话', r4.ok && r4.legs.length === 1 && r4.legs[0].floor === 1000, { ok: r4.ok, why: r4.why, legs: r4.legs?.length });
  if (r4.ok) {
    const w = await walk(c, r4.legs);
    check('照路线走到那一格旁边', w.problems.length === 0 && w.floor === 1000 && Math.max(Math.abs(w.x - 56), Math.abs(w.y - 123)) === 1, { ...w });
  }

  // 5. 限速：连着要两次都会回话，第二次延后（不能静默丢掉）
  const m5 = c.sequence, t5 = Date.now();
  c.send({ t: 'PathReq', seq: 21, quest: 2, floor: 0, x: 0, y: 0 });
  c.send({ t: 'PathReq', seq: 22, quest: 2, floor: 0, x: 0, y: 0 });
  await c.wait('PathReply', m => m.seq === 21, 8000, m5);
  await c.wait('PathReply', m => m.seq === 22, 8000, m5);
  const replies = c.all.filter(m => m.t === 'PathReply' && m._seq > m5).map(m => m.seq);
  check('限速：连着要两次都会回话（第二次延后）', replies.length === 2 && replies[0] === 21 && replies[1] === 22, { replied: replies, ms: Date.now() - t5 });
} catch (error) {
  check('脚本异常', false, { error: error.message });
} finally {
  await c.close();
  const failed = checks.filter(x => !x.passed);
  console.log(JSON.stringify({ checks: checks.length, failed: failed.length }));
  process.exitCode = failed.length ? 1 : 0;
}
