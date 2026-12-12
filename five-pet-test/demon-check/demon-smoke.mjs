import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { writeFileSync } from 'node:fs';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

// Deliberately no account, endpoint, registration, or arbitrary GM overrides.
const endpoint = 'ws://127.0.0.1:8802/ws';
const account = 'duotestb', character = '双宠乙';
const mode = process.argv[2] ?? 'inspect';
assert.ok(['inspect', 'run', 'quota'].includes(mode));
const boxes = new Set([25816, 25820, 25821, 25824, 25825, 25827, 25801, 25802, 25804, 25814, 25815, 26041]);
const runID = new Date().toISOString().replaceAll(':', '-').replaceAll('.', '-');
const resultURL = new URL(`./demon-${mode}-${runID}-results.json`, import.meta.url);
const report = { endpoint, account, character, mode, startedAt: new Date().toISOString(), checks: [], battles: [], failures: [], protocol: [] };
const clients = [];
let c;
function save() { writeFileSync(resultURL, JSON.stringify(report, null, 2)); }
function check(name, passed, detail = {}) {
  const r = { name, passed: !!passed, ...detail };
  report.checks.push(r);
  if (!passed) { report.failures.push(r); process.exitCode = 1; }
  console.log(JSON.stringify(r)); save();
}
const alive = f => f && f.hp > 0 && !f.dead && !f.gone;
const boxCount = inv => (inv?.items ?? []).filter(i => boxes.has(i.id)).reduce((n, i) => n + Math.max(1, i.pile), 0);
function trackTurn(client, turn) {
  const updateHP = (f, hp, dead = false, gone = false) => {
    if (!f) return;
    f.hp = hp; f.dead = dead || hp <= 0; if (gone) f.gone = true;
  };
  for (const e of turn.events) {
    const a = client.fighters.get(e.actor), t = client.fighters.get(e.target);
    if (['attack', 'counter'].includes(e.kind) || (e.kind === 'magic' && e.result === 'damage')) {
      updateHP(t, e.hp, e.dead, e.fly !== 0); updateHP(a, e.actorHp);
    } else if (['heal', 'revive', 'magic', 'item'].includes(e.kind) && e.target >= 0) {
      updateHP(t, e.hp, e.dead, e.fly !== 0);
    } else if (['poison', 'regen', 'stun', 'none'].includes(e.kind)) {
      updateHP(a, e.hp, e.dead);
    }
    if (e.kind === 'leave' || e.kind === 'flee' || (e.kind === 'escape' && e.ok)) {
      if (a) a.gone = true;
      if (e.kind !== 'leave') for (const f of client.fighters.values()) if (f.ownerSlot === e.actor && f.petSlot >= 0) f.gone = true;
    }
    if (e.kind === 'capture' && e.ok && t) t.gone = true;
    if (e.kind === 'petin' && t) t.gone = true;
    if (e.kind === 'petout') client.fighters.set(e.target, { slot: e.target, name: e.name, hp: e.hp, maxHp: e.maxHp, ownerSlot: e.ownerSlot, petSlot: e.petSlot });
  }
}
function connect() {
  const ws = new WebSocket(endpoint), queue = [], listeners = new Set();
  let sendTail = Promise.resolve();
  const client = {
    ws, queue, closed: false, fighters: new Map(), objects: new Map(), sequence: 0,
    send(m) {
      assert.equal(new URL(ws.url).port, '8802');
      if (m.t === 'Login') assert.equal(m.account, account);
      if (m.t === 'GmCommand') assert.match(m.text, /^\/(lv|stat|heal|petlv|clearbag|item|warp)( |$)/);
      // The server permits 40 messages/second, including heartbeats and Ping.
      // Serialize outbound traffic below that limit; never resend a battle turn.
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
    async barrier() {
      const seq = Date.now(); client.send({ t: 'Ping', seq });
      await client.wait('Pong', m => m.seq === seq);
    },
    async gm(text) {
      await delay(100); const mark = client.sequence;
      client.send({ t: 'GmCommand', text });
      const m = await client.wait('ChatMsg', m => m.from === 'GM', 12000, mark);
      report.protocol.push({ direction: 'gm', text, response: m.text });
      await client.barrier(); return m;
    },
    async close() {
      clearInterval(client.beat);
      if (!client.closed) { ws.close(); await new Promise(resolve => ws.addEventListener('close', resolve, { once: true })); }
    }
  };
  ws.addEventListener('message', event => {
    const m = fillDefaults(JSON.parse(String(event.data)));
    Object.defineProperty(m, '_seq', { value: ++client.sequence });
    if (m.t === 'Pets') client.pets = m;
    if (m.t === 'Inventory') client.inventory = m;
    if (m.t === 'Status') client.status = m;
    if (m.t === 'EnterFloor') client.floor = m;
    if (m.t === 'ObjAppear') for (const o of m.objs) client.objects.set(o.id, o);
    if (m.t === 'BattleStart') {
      client.start = m; client.end = null;
      client.fighters = new Map(m.fighters.map(f => [f.slot, { ...f, dead: false, gone: false }]));
    }
    if (m.t === 'BattleTurn') trackTurn(client, m);
    if (m.t === 'BattleEnd') client.end = m;
    if (['NpcWindow', 'BattleStart', 'BattleTurn', 'BattleEnd', 'ChatMsg', 'Error'].includes(m.t)) report.protocol.push({ at: new Date().toISOString(), ...m });
    queue.push(m); for (const test of listeners) test();
  });
  ws.addEventListener('close', () => { client.closed = true; clearInterval(client.beat); for (const test of listeners) test(); });
  client.beat = setInterval(() => { if (ws.readyState === WebSocket.OPEN) client.send({ t: 'ClientBeat', seq: Date.now() }); }, 5000);
  clients.push(client); return client;
}
async function login() {
  const client = connect(); await client.wait('Hello');
  client.send({ t: 'Login', account, password: createHash('md5').update('DuoTestOnly42!').digest('hex') });
  const auth = await client.wait('AuthResult'); assert.equal(auth.ok, true, auth.message);
  await client.wait('ServerList'); client.send({ t: 'SelectLine', id: 1 }); await client.wait('LineSelected');
  client.send({ t: 'CharList' }); const list = await client.wait('CharListResult');
  const char = list.chars.find(x => x.name === character); assert.ok(char, 'Existing test character is required');
  client.send({ t: 'CharEnter', id: char.id });
  await client.wait('EnterFloor'); await client.wait('Pets'); await client.wait('Inventory'); await client.wait('GmMenu');
  client.send({ t: 'StayEncount', on: false }); client.send({ t: 'AutoBattle', on: false }); client.send({ t: 'Party', request: 0 });
  await client.barrier();
  client.npc = [...client.objects.values()].find(o => o.name === '魔王挑战使者');
  assert.equal(client.floor.floor, 2000, 'Do not warp or touch other maps');
  assert.ok(client.npc, 'Demon NPC must appear through ObjAppear');
  report.protocol.push({ login: { floor: client.floor, npc: client.npc, status: client.status, pets: client.pets, inventory: client.inventory } });
  return client;
}
// 战败时玩家可能被击飞回记录点（原版规则，击飞者同样没有奖励），回到使者身边才能继续后面的检查。
async function backToNpc() {
  if (c.floor && c.floor.floor === 2000 && Math.max(Math.abs(c.floor.x - 71), Math.abs(c.floor.y - 36)) <= 2) return;
  const mark = c.sequence;
  await c.gm('/warp 2000 71 36');
  await c.wait('EnterFloor', m => m.floor === 2000, 12000, mark);
  c.npc = [...c.objects.values()].find(o => o.name === '魔王挑战使者');
  assert.ok(c.npc, 'Demon NPC must appear after returning to the village');
}
async function menu() {
  await backToNpc();
  const mark = c.sequence; c.send({ t: 'Talk', id: c.npc.id });
  const m = await c.wait('NpcWindow', m => m.id === c.npc.id && m.seq === 1, 12000, mark);
  const match = /今日获奖 (\d+)\/10 · 待领 (\d+) 盒/.exec(m.text); assert.ok(match, m.text);
  return { wins: +match[1], pending: +match[2], text: m.text };
}
async function choose(choice) {
  const mark = c.sequence; c.send({ t: 'NpcWindowReply', id: c.npc.id, seq: 1, button: 0, data: String(choice) });
  return c.wait('NpcWindow', m => m.id === c.npc.id, 12000, mark);
}
async function challenge(hard = false) {
  await menu(); const confirmation = await choose(hard ? 2 : 1);
  assert.equal(confirmation.seq, hard ? 3 : 2, confirmation.text);
  const mark = c.sequence;
  c.send({ t: 'NpcWindowReply', id: c.npc.id, seq: confirmation.seq, button: 4, data: '' });
  return c.wait('BattleStart', () => true, 12000, mark);
}
async function commandRound(kind = 'attack', petKind = kind, targetOverride) {
  const livingEnemies = [...c.fighters.values()].filter(f => f.slot >= 10 && alive(f)).sort((a, b) => a.slot - b.slot);
  const target = targetOverride ?? livingEnemies[0]?.slot ?? -1;
  const pets = [...c.fighters.values()].filter(f => f.ownerSlot === c.start.mySlot && f.petSlot >= 0 && alive(f));
  if (alive(c.fighters.get(c.start.mySlot))) c.send({ t: 'BattleCommand', kind, target: ['guard', 'none', 'escape'].includes(kind) ? -1 : target });
  for (const f of pets) {
    const p = c.pets.pets.find(p => p.slot === f.petSlot);
    const sk = p?.skills.find(s => s.func === (petKind === 'attack' ? 'PETSKILL_NormalAttack' : 'PETSKILL_NormalGuard'));
    assert.ok(sk, `Missing pet skill: ${f.petSlot}`);
    c.send({ t: 'BattlePetCommand', slot: f.slot, skill: sk.slot, target: petKind === 'attack' ? target : f.slot });
  }
}
async function fight(label, { hard = false, loss = false, capture = false } = {}) {
  await c.gm('/heal');
  const start = await challenge(hard);
  const b = { label, hard, start, rounds: [], messages: [], startedAt: new Date().toISOString() };
  report.battles.push(b); const logFrom = report.protocol.length;
  if (start.surprise === 2) b.rounds.push(await c.wait('BattleTurn'));
  for (let n = 0; n < 150 && !c.end; n++) {
    const mark = c.sequence;
    await commandRound(loss ? 'guard' : capture && n < 3 ? 'capture' : 'attack', loss || capture && n < 3 ? 'guard' : 'attack', capture && n < 3 ? 15 + n : undefined);
    const turn = await c.wait(['BattleTurn', 'BattleEnd'], () => true, 12000, mark);
    if (turn.t === 'BattleTurn') b.rounds.push(turn);
    await c.barrier();
    if (n % 10 === 0) { console.log(JSON.stringify({ battle: label, round: n + 1, fighters: [...c.fighters.values()].map(f => ({ slot: f.slot, hp: f.hp, dead: f.dead, gone: f.gone })) })); save(); }
  }
  assert.ok(c.end, `Battle ${label} exceeded round limit`);
  await c.barrier();
  b.end = c.end;
  b.finalFighters = [...c.fighters.values()];
  b.messages = report.protocol.slice(logFrom).filter(m => m.t === 'ChatMsg');
  b.quota = await menu(); b.boxesAfter = boxCount(c.inventory); b.statusAfter = c.status;
  check(`${label}:complete`, b.end.result === (loss ? 'lose' : 'win'), { result: b.end.result, rounds: b.rounds.length, quota: b.quota, finalEnemies: b.finalFighters.filter(f => f.slot >= 10).map(f => ({ slot: f.slot, hp: f.hp, dead: f.dead, gone: f.gone })) });
  if (!loss) check(`${label}:all-three-killed`, b.finalFighters.filter(f => f.slot >= 10).length === 3 && b.finalFighters.filter(f => f.slot >= 10).every(f => f.hp <= 0 || f.dead));
  save(); return b;
}
async function petStates(active) {
  for (const p of c.pets.pets.slice(0, 5)) {
    const mark = c.sequence;
    c.send({ t: 'PetState', slot: p.slot, state: active ? p.slot === 4 ? 'battle' : 'standby' : 'rest' });
    await c.wait('Pets', () => true, 12000, mark);
  }
  await c.barrier();
}
async function openBox() {
  const beforeInv = structuredClone(c.inventory), beforePets = structuredClone(c.pets);
  const item = c.inventory.items.find(i => boxes.has(i.id)); assert.ok(item, 'Need an actually awarded box');
  const mark = c.sequence; c.send({ t: 'ItemUse', slot: item.slot, target: 0 });
  await c.wait('Inventory', () => true, 12000, mark); await c.wait('Pets', () => true, 12000, mark); await c.barrier();
  const added = c.pets.pets.filter(p => !beforePets.pets.some(old => old.slot === p.slot));
  check('awarded-box-adds-pet-and-consumes-one', c.pets.pets.length === beforePets.pets.length + 1 && boxCount(beforeInv) - boxCount(c.inventory) === 1,
    { item, boxesBefore: boxCount(beforeInv), boxesAfter: boxCount(c.inventory), petsBefore: beforePets.pets.length, petsAfter: c.pets.pets.length, added });
}
async function finishQuota() {
  let q = await menu();
  while (q.wins < 10) {
    const before = q.wins, count = boxCount(c.inventory);
    const b = await fight(`daily-win-${before + 1}`);
    q = b.quota;
    check(`daily-win-${before + 1}:exactly-one-award`, q.wins === before + 1 && boxCount(c.inventory) === count + 1, { before, after: q.wins, boxDelta: boxCount(c.inventory) - count });
    assert.ok(q.wins > before, 'Quota did not advance; stop rather than loop');
  }
  const mark = c.sequence; const denied = await choose(1); await c.barrier();
  check('eleventh-normal-challenge-rejected', denied.seq === 4 && /10次/.test(denied.text) && !c.queue.some(m => m.t === 'BattleStart' && m._seq > mark), { window: denied, quota: await menu() });
  const hardDenied = await choose(2);
  check('hard-shares-daily-cap', hardDenied.seq === 4 && /10次/.test(hardDenied.text), { window: hardDenied });
  await c.close(); c = await login(); const after = await menu();
  check('quota-persists-after-disconnect-login', after.wins === 10 && after.pending === q.pending, { quota: after });
  await openBox();
  await c.gm('/heal');
}
try {
  c = await login(); const initial = await menu();
  report.initial = { quota: initial, status: c.status, pets: c.pets, inventory: c.inventory, npc: c.npc, floor: c.floor };
  console.log(JSON.stringify({ initial: report.initial })); save();
  if (mode === 'run') {
    assert.equal(initial.wins, 0, 'Fresh daily quota required for complete scenario');
    assert.equal(initial.pending, 0, 'Do not mix existing pending awards');
    await c.gm('/lv 79'); await menu(); const low = await choose(1); await c.barrier();
    check('level-79-rejected', low.seq === 4 && /80级/.test(low.text), { window: low });
    await c.gm('/lv 100'); await c.gm('/stat 500 450 400 180');
    for (const p of c.pets.pets.slice(0, 5)) await c.gm(`/petlv ${p.slot} 100`);
    await c.gm('/heal'); await petStates(true);
    for (const hard of [false, true]) {
      await menu(); const conf = await choose(hard ? 2 : 1); const mark = c.sequence;
      c.send({ t: 'NpcWindowReply', id: c.npc.id, seq: conf.seq, button: 8, data: '' });
      await c.barrier(); await delay(120); const q = await menu();
      check(`${hard ? 'hard' : 'normal'}-cancel-no-battle`, !c.queue.some(m => m.t === 'BattleStart' && m._seq > mark) && q.wins === 0, { confirmation: conf, quota: q });
    }
    await petStates(false); await c.gm('/stat 500 0 0 0'); const expBefore = c.status.exp;
    const loss = await fight('intentional-defeat', { hard: true, loss: true });
    check('defeat-no-quota-or-exp-deduction', loss.end.result === 'lose' && loss.quota.wins === 0 && loss.quota.pending === 0 && loss.statusAfter.exp === expBefore,
      { expBefore, expAfter: loss.statusAfter.exp, boxes: boxCount(c.inventory) });
    await c.gm('/stat 500 450 400 180'); await c.gm('/heal'); await petStates(true);
    const before = boxCount(c.inventory);
    const hard = await fight('hard-capture-rage-win', { hard: true, capture: true });
    const enemies = hard.start.fighters.filter(f => f.slot >= 10);
    check('hard-three-enemies', enemies.length === 3 && enemies[0].name.includes('困难') && enemies[0].maxHp === 7600, { enemies });
    const captures = hard.rounds.flatMap(r => r.events).filter(e => e.kind === 'capture');
    check('boss-and-guards-capture-attempts-fail', [15, 16, 17].every(slot => captures.some(e => e.target === slot && !e.ok)) && captures.every(e => !e.ok), { captures });
    const rage = hard.messages.filter(m => m.text.includes('陷入狂暴'));
    const bossHPByRound = hard.rounds.map(r => ({ round: r.turn, hp: r.events.filter(e => e.target === 15 && ['attack', 'counter', 'magic'].includes(e.kind)).at(-1)?.hp })).filter(x => x.hp !== undefined);
    check('half-hp-enrage-observed-once', rage.length === 1 && bossHPByRound.some(x => x.hp > 0 && x.hp <= 3800), { rage, bossHPByRound });
    check('hard-win-exactly-one-box', hard.quota.wins === 1 && hard.quota.pending === 0 && boxCount(c.inventory) === before + 1, { before, after: boxCount(c.inventory), items: c.inventory.items.filter(i => boxes.has(i.id)) });
    await openBox();
    await petStates(false); await c.gm('/stat 500 0 0 0');
    const earnedExp = c.status.exp, keptBoxes = boxCount(c.inventory);
    const secondLoss = await fight('defeat-with-earned-exp', { hard: true, loss: true });
    check('defeat-preserves-earned-exp-and-existing-quota', earnedExp > 0 && secondLoss.end.result === 'lose' && secondLoss.statusAfter.exp === earnedExp && secondLoss.quota.wins === 1 && secondLoss.quota.pending === 0 && boxCount(c.inventory) === keptBoxes,
      { expBefore: earnedExp, expAfter: secondLoss.statusAfter.exp, wins: secondLoss.quota.wins, keptBoxes });
    await c.gm('/stat 500 450 400 180'); await c.gm('/heal'); await petStates(true);
    await c.gm('/clearbag 确定');
    for (let n = 0; n < 4; n++) await c.gm('/item 13088 20');
    const full = c.inventory.items.filter(i => i.slot >= 9); assert.equal(full.length, 45, 'Need all 45 bag slots occupied');
    check('bag-filled-45-slots', full.length === 45, { itemIds: [...new Set(full.map(i => i.id))] });
    const pending = await fight('normal-full-bag-win');
    check('full-bag-win-becomes-pending', pending.quota.wins === 2 && pending.quota.pending === 1 && boxCount(c.inventory) === 0, { quota: pending.quota, messages: pending.messages });
    await choose(3); const stillFull = await menu();
    check('claim-while-full-keeps-pending', stillFull.pending === 1 && boxCount(c.inventory) === 0, { quota: stillFull });
    await c.gm('/clearbag 确定'); await menu(); await choose(3); await c.barrier(); const claimed = await menu();
    check('claim-after-clear-delivers-one', claimed.wins === 2 && claimed.pending === 0 && boxCount(c.inventory) === 1, { quota: claimed, inventory: c.inventory });
    await choose(3); await c.barrier(); const repeat = await menu();
    check('repeat-claim-does-not-duplicate', repeat.pending === 0 && repeat.wins === 2 && boxCount(c.inventory) === 1, { quota: repeat, inventory: c.inventory });
    await finishQuota();
  } else if (mode === 'quota') {
    await c.gm('/lv 100'); await c.gm('/stat 500 450 400 180'); await c.gm('/heal'); await petStates(true); await finishQuota();
  }
} catch (error) {
  report.failures.push({ fatal: error.message, stack: error.stack, state: c ? { floor: c.floor, status: c.status, fighters: [...c.fighters.values()], end: c.end, lastMessages: c.queue.slice(-10) } : undefined });
  console.error(JSON.stringify({ fatal: error.message })); process.exitCode = 1;
} finally {
  report.finishedAt = new Date().toISOString(); save();
  for (const client of clients) await client.close();
  console.log(JSON.stringify({ resultFile: resultURL.pathname, checks: report.checks.length, failures: report.failures.length, battles: report.battles.length }));
}
