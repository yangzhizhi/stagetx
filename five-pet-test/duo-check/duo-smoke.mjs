import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { writeFileSync } from 'node:fs';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const mode = process.argv[2] ?? 'combat';
const md5 = text => createHash('md5').update(text).digest('hex');
const clients = [];
const val = (x, key) => x[key] ?? 0;
function connect(account) {
  const ws = new WebSocket('ws://127.0.0.1:8802/ws');
  const queue = [], listeners = new Set();
  const c = { ws, account, queue, bag: null, start: null, floor: null, closed: false,
    send: message => ws.send(JSON.stringify(message)),
    wait(type, pred = () => true, ms = 15000) {
      return new Promise((resolve, reject) => {
        const finish = (err, message) => { clearTimeout(timer); listeners.delete(check); err ? reject(err) : resolve(message); };
        const timer = setTimeout(() => finish(new Error(`${account} timeout ${type}: ${JSON.stringify(queue.slice(-3))}`)), ms);
        const check = () => {
          const i = queue.findIndex(m => m.t === type && pred(m));
          if (i >= 0) finish(null, queue.splice(i, 1)[0]);
          else if (c.closed) finish(new Error(`${account} closed`));
        };
        listeners.add(check); check();
      });
    },
    async gm(text) {
      await delay(80);
      c.send({ t: 'GmCommand', text });
      return c.wait('ChatMsg', m => m.from === 'GM');
    }
  };
  ws.addEventListener('message', event => {
    const m = fillDefaults(JSON.parse(String(event.data)));
    if (m.t === 'Pets') c.bag = m;
    if (m.t === 'EnterFloor') c.floor = m;
    if (m.t === 'BattleStart') c.start = m;
    queue.push(m); for (const check of listeners) check();
  });
  ws.addEventListener('close', () => { c.closed = true; for (const check of listeners) check(); });
  clients.push(c);
  return c;
}
async function login(account, name) {
  const c = connect(account);
  await c.wait('Hello');
  c.send({ t: 'Login', account, password: md5('DuoTestOnly42!') });
  let auth = await c.wait('AuthResult');
  if (!auth.ok) {
    await delay(100);
    c.send({ t: 'Register', account, password: md5('DuoTestOnly42!'), secret: md5('DuoTestSecret42!') });
    auth = await c.wait('AuthResult');
  }
  assert.equal(auth.ok, true, auth.message);
  await c.wait('ServerList');
  c.send({ t: 'SelectLine', id: 1 }); await c.wait('LineSelected');
  c.send({ t: 'CharList' });
  let list = await c.wait('CharListResult');
  if (!(list.chars ?? []).some(x => x.name === name)) {
    c.send({ t: 'CharCreate', name, sprite: 100000, face: 30007, vital: 10, str: 10, tgh: 0, dex: 0, earth: 10, water: 0, fire: 0, wind: 0, hometown: 0 });
    const result = await c.wait('CharCreateResult'); assert.equal(result.ok, true, result.message);
    list = await c.wait('CharListResult', x => x.chars?.some(y => y.name === name));
  }
  c.send({ t: 'CharEnter', id: list.chars.find(x => x.name === name).id });
  await c.wait('EnterFloor'); await c.wait('Pets');
  if (mode === 'bootstrap') return c;
  await c.wait('GmMenu');
  c.send({ t: 'StayEncount', on: false });
  c.send({ t: 'AutoBattle', on: false });
  c.send({ t: 'Party', request: 0 });
  await c.gm('/lv 100');
  for (let i = c.bag.pets.length; i < 5; i++) await c.gm('/pet 353 40');
  for (let i = 0; i < 5; i++) {
    await c.gm(`/petai ${i} 10000`);
    await delay(80); c.send({ t: 'PetState', slot: i, state: i === 4 ? 'battle' : 'standby' });
  }
  await c.gm('/heal');
  return c;
}
async function commandRound(a, b, kind = 'guard', skipLast = false) {
  for (const c of [a, b]) {
    c.send({ t: 'BattleCommand', kind, target: kind === 'attack' ? 15 : -1 });
    const pets = c.start.fighters.filter(f => val(f, 'ownerSlot') === val(c.start, 'mySlot') && val(f, 'petSlot') >= 0);
    for (let i = 0; i < pets.length; i++) {
      if (skipLast && c === b && i === pets.length - 1) continue;
      const f = pets[i];
      const p = c.bag.pets.find(p => val(p, 'slot') === val(f, 'petSlot'));
      const sk = p.skills.find(s => s.func === (kind === 'guard' ? 'PETSKILL_NormalGuard' : 'PETSKILL_NormalAttack'));
      assert.ok(sk, 'missing pet skill');
      c.send({ t: 'BattlePetCommand', slot: f.slot, skill: val(sk, 'slot'), target: kind === 'guard' ? f.slot : 15 });
    }
  }
}
try {
  if (mode === 'bootstrap') {
    await login('duotesta', '双宠甲'); await login('duotestb', '双宠乙');
    console.log('BOOTSTRAPPED_TEST_ACCOUNTS');
  } else if (mode === 'partner') {
    const b = await login('duotestb', '双宠乙');
    await b.gm('/warp 1000 48 82');
    b.send({ t: 'Turn', dir: 1 });
    console.log('PARTNER_READY');
    const terminal = new AbortController();
    process.once('SIGINT', () => terminal.abort());
    await new Promise(resolve => {
      terminal.signal.addEventListener('abort', resolve);
      const interval = setInterval(() => {
        if (b.closed || terminal.signal.aborted) { clearInterval(interval); resolve(); return; }
        b.send({ t: 'ClientBeat', seq: Date.now() });
        if (!b.start) b.send({ t: 'Party', request: 1 });
      }, 2000);
    });
  } else {
    const a = await login('duotesta', '双宠甲');
    const b = await login('duotestb', '双宠乙');
    await a.gm('/warp 1000 47 82'); await b.gm('/warp 1000 48 82');
    if (mode === 'seed') {
      console.log('SEEDED_TWO_PLAYERS_WITH_FIVE_PETS');
    } else {
      b.send({ t: 'Turn', dir: 1 }); await delay(100);
      b.send({ t: 'Party', request: 1 });
      assert.equal((await b.wait('PartyResult', m => m.request === 1)).ok, true);
      await delay(100); a.send({ t: 'GmCommand', text: '/encount 1 1' });
      const starts = await Promise.all([a.wait('BattleStart'), b.wait('BattleStart')]);
      for (const [i, s] of starts.entries()) {
        assert.equal(s.petLimit, 4); assert.equal(val(s, 'mySlot'), i);
        assert.equal(s.speed, 400);
        assert.equal(s.fighters.filter(f => f.slot < 10).length, 10);
        for (const owner of [0, 1]) {
          const pets = s.fighters.filter(f => val(f, 'ownerSlot') === owner && val(f, 'petSlot') >= 0);
          assert.equal(pets.length, 4);
          assert.deepEqual(pets.map(f => val(f, 'petSlot')).sort((x, y) => x-y), [0, 1, 2, 4]);
        }
      }
      writeFileSync(new URL('./battle-start.json', import.meta.url), JSON.stringify(starts[0]));
      writeFileSync(new URL('./pets.json', import.meta.url), JSON.stringify(a.bag));
      if (starts[0].surprise === 2) await Promise.all([a.wait('BattleTurn'), b.wait('BattleTurn')]);
      a.queue.length = 0; b.queue.length = 0;
      a.send({ t: 'BattlePetCommand', slot: 2, skill: 0, target: 15 });
      a.send({ t: 'BattleCommand', kind: 'pet', target: 2, item: 3 });
      await commandRound(a, b, 'guard', true);
      await delay(250);
      assert.ok(!a.queue.some(m => m.t === 'BattleTurn'), 'resolved before final pet command');
      const last = b.start.fighters.filter(f => val(f, 'ownerSlot') === 1 && val(f, 'petSlot') >= 0).at(-1);
      const sk = b.bag.pets.find(p => val(p, 'slot') === val(last, 'petSlot')).skills.find(s => s.func === 'PETSKILL_NormalGuard');
      b.send({ t: 'BattlePetCommand', slot: last.slot, skill: val(sk, 'slot'), target: last.slot });
      const turns = await Promise.all([a.wait('BattleTurn'), b.wait('BattleTurn')]);
      assert.equal(turns[0].events.filter(e => e.kind === 'guard' && e.actor < 10).length, 10);
      for (let turn = 0; turn < 25 && !a.queue.some(m => m.t === 'BattleEnd'); turn++) {
        await delay(150);
        if (a.queue.some(m => m.t === 'BattleEnd')) break;
        await commandRound(a, b, 'attack');
        await Promise.all([a.wait('BattleTurn'), b.wait('BattleTurn')]);
      }
      const ends = await Promise.all([a.wait('BattleEnd'), b.wait('BattleEnd')]);
      for (const end of ends) {
        assert.equal(end.result, 'win'); assert.equal(end.pets.length, 4);
        assert.deepEqual(end.pets.map(p => val(p, 'slot')).sort((x, y) => x-y), [0, 1, 2, 4]);
      }
      await a.gm('/heal'); await b.gm('/heal');
      console.log(JSON.stringify({ players: 2, petsPerPlayer: 4, totalAllies: 10, independentGuards: 10, blockedCrossOwner: true, waitedForEighthPet: true, results: ends.map(e => ({ result: e.result, pets: e.pets.length })) }));
    }
  }
} finally {
  for (const c of clients) c.ws.close();
}
