// 隔离验证：转生链上的四个洞窟任务（琉璃 39 / 深红 40 / 玄黄 42 / 碧青 46）以及相关任务，自动寻路走不走得到。
// 只连 8802 的隔离测试服与 GM 测试号，不碰正式服。
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const endpoint = 'ws://127.0.0.1:8802/ws';
const account = 'duotestb', character = '双宠乙';
const MOVE = [[-1, 1], [-1, 0], [-1, -1], [0, -1], [1, -1], [1, 0], [1, 1], [0, 1]];

// 事件编号 → 任务名（客户端任务面板里的编号）
const QUESTS = [
  [39, '琉璃洞窟(一)　拉鲁（森林的独栋房屋）'],
  [40, '深红洞窟　真红（长老房间）'],
  [42, '玄黄洞窟(一)　姆哈萨（萨伊那斯）'],
  [46, '碧青的洞窟　水的使者（奇喀喀村）'],
  [41, '玄黄洞窟(一)　威尔（玄黄的洞窟地下１５楼）'],
  [9, '梦德洞窟　村姑（柯尔克村）'],
  [10, '梦德洞窟　村姑（霍特尔村）'],
  [11, '梦德洞窟　卡坦的年轻人（卡坦村）'],
  [32, '梦幻洞窟　村中的老人（奇努伊村）'],
  [33, '梦幻洞窟　村中的老人（奇努伊村）'],
  [34, '梦幻洞窟　村中的老人（奇努伊村）'],
  [69, '精灵王任务　愿藏的祖父（玛丽娜丝渔村）'],
  [70, '精灵王任务　新藏（蛙洞地下2楼）'],
  [9102, '漆黑洞窟·找精灵王转生（吉鲁岛守门人２ / 地下20楼精灵王）'],
];
const STARTS = [
  { name: '玛丽娜丝渔村', floor: 2000, x: 67, y: 63 },
  { name: '萨姆吉尔村', floor: 1000, x: 50, y: 117 },
];

function connect() {
  const ws = new WebSocket(endpoint), queue = [], listeners = new Set(), all = [];
  let sendTail = Promise.resolve();
  const client = {
    ws, queue, all, closed: false, objects: new Map(), sequence: 0, pos: null,
    send(m) {
      assert.equal(new URL(ws.url).port, '8802');
      if (m.t === 'Login') assert.equal(m.account, account);
      if (m.t === 'GmCommand') assert.match(m.text, /^\/(warp|noenc|town)( |$)/);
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

let seq = 100;
async function ask(c, quest) {
  const mark = c.sequence, my = ++seq;
  c.send({ t: 'PathReq', seq: my, quest, floor: 0, x: 0, y: 0 });
  const r = await c.wait('PathReply', m => m.seq === my, 20000, mark);
  const legs = r.legs ?? [];
  return {
    ok: r.ok, why: r.why, name: r.name, floor: r.floor, x: r.x, y: r.y,
    legs: legs.length, steps: legs.reduce((a, l) => a + l.dirs.length, 0),
    floors: legs.map(l => l.floor),
  };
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
const rows = [];
try {
  await c.gm('/noenc');
  for (const s of STARTS) {
    const mark = c.sequence;
    await c.gm(`/warp ${s.floor} ${s.x} ${s.y}`);
    await c.wait('EnterFloor', m => m.floor === s.floor, 12000, mark);
    await c.barrier();
    for (const [quest, label] of QUESTS) {
      const r = await ask(c, quest);
      rows.push({ from: s.name, quest, label, ...r });
      console.log(JSON.stringify({ from: s.name, quest, label, ...r }));
      await delay(600); // 限速 500ms
    }
  }
} catch (error) {
  console.log(JSON.stringify({ error: error.message }));
} finally {
  await c.close();
}
console.log('--- 汇总 ---');
for (const r of rows) {
  console.log(`${r.from} → ${String(r.quest).padStart(4)} ${r.ok ? `走到「${r.name}」@${r.floor}(${r.x},${r.y}) ${r.legs} 段 ${r.steps} 步` : `走不到：${r.why}`}`);
}
