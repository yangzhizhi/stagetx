import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';

const mode = process.argv[2] ?? 'combat';
const account = 'fivepettest';
const password = 'FivePetTest42!';
const md5 = value => createHash('md5').update(value).digest('hex');
const ws = new WebSocket('ws://127.0.0.1:8801/ws');
const messages = [];
const listeners = new Set();
let lastEnter = null; // 最近一次 EnterFloor（login() 会把它从 messages 里取走，这里留一份看 step / 起点）
const value = (message, key) => message[key] ?? 0;
let closed = false;
ws.addEventListener('message', event => {
  const message = JSON.parse(String(event.data));
  if (message.t === 'EnterFloor') lastEnter = message;
  messages.push(message);
  for (const notify of listeners) notify();
});
ws.addEventListener('close', () => {
  closed = true;
  for (const notify of listeners) notify();
});
function wait(type, predicate = () => true, timeout = 10000) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => finish(new Error(`Timeout waiting for ${type}; recent messages ${JSON.stringify(messages.slice(-4))}`)), timeout);
    const finish = (error, result) => {
      clearTimeout(timer);
      listeners.delete(check);
      if (error) reject(error); else resolve(result);
    };
    const check = () => {
      const index = messages.findIndex(message => (Array.isArray(type) ? type.includes(message.t) : message.t === type) && predicate(message));
      if (index >= 0) finish(null, messages.splice(index, 1)[0]);
      else if (closed) finish(new Error(`Socket closed while waiting for ${type}`));
    };
    listeners.add(check);
    check();
  });
}
const send = message => ws.send(JSON.stringify(message));
async function gm(text) {
  send({ t: 'GmCommand', text });
  const response = await wait('ChatMsg', message => message.from === 'GM');
  console.log(text, response.text);
  return response;
}
async function login() {
  await wait('Hello');
  send({ t: mode === 'seed' ? 'Register' : 'Login', account, password: md5(password), secret: md5('TestOnlySecret42') });
  const auth = await wait('AuthResult');
  assert.equal(auth.ok, true, auth.message);
  await wait('ServerList');
  send({ t: 'SelectLine', id: 1 });
  await wait('LineSelected');
  if (mode === 'seed') {
    send({ t: 'CharCreate', name: '五宠测试员', sprite: 100000, face: 30007, vital: 10, str: 10, tgh: 0, dex: 0, earth: 10, water: 0, fire: 0, wind: 0, hometown: 0 });
    const result = await wait('CharCreateResult');
    assert.equal(result.ok, true, JSON.stringify(result));
    await wait('CharListResult', message => message.chars?.length > 0);
  }
  send({ t: 'CharList' });
  const list = await wait('CharListResult', message => message.chars?.length > 0);
  const grantChar = mode === 'raptors' || mode === 'fixture' || mode === 'dailycap' || mode === 'green' || mode === 'beluka' || mode === 'show';
  let character = list.chars.find(character => character.name === (grantChar ? '暴龙发放员' : '五宠测试员'));
  if (grantChar && !character) {
    send({ t: 'CharCreate', name: '暴龙发放员', sprite: 100000, face: 30007, vital: 10, str: 10, tgh: 0, dex: 0, earth: 10, water: 0, fire: 0, wind: 0, hometown: 0 });
    const result = await wait('CharCreateResult');
    assert.equal(result.ok, true, JSON.stringify(result));
    const created = await wait('CharListResult', message => message.chars?.some(c => c.name === '暴龙发放员'));
    character = created.chars.find(c => c.name === '暴龙发放员');
  }
  assert.ok(character);
  send({ t: 'CharEnter', id: character.id });
  await wait('EnterFloor');
  return await wait('Pets');
}
try {
  let bag = await login();
  if (mode === 'seed') {
    console.log('Created isolated test account and character.');
  } else {
    await wait('GmMenu');
    if (mode === 'pages') {
      send({ t: 'StayEncount', on: false });
      send({ t: 'AutoBattle', on: false });
      await gm('/warp 1000 47 82');
      const setState = async (slot, state) => {
        await new Promise(resolve => setTimeout(resolve, 60));
        send({ t: 'PetState', slot, state });
        return await wait('Pets');
      };
      for (let i = bag.pets?.length ?? 0; i < 24; i++) {
        await new Promise(resolve => setTimeout(resolve, 60));
        await gm('/pet 353 20');
      }
      messages.splice(0, messages.length);
      bag = await setState(0, 'rest');
      assert.equal(bag.pets.length, 24);
      await gm('/pet 353 20');
      for (const p of bag.pets) {
        if (p.state === 'ride') continue;
        bag = await setState(value(p, 'slot'), 'rest');
      }
      for (const slot of [0, 6, 12, 18]) bag = await setState(slot, 'standby');
      bag = await setState(23, 'standby');
      assert.equal(bag.pets.find(p => value(p, 'slot') === 23).state, 'rest');
      bag = await setState(23, 'battle');
      assert.equal(bag.battle, 23);
      assert.equal(bag.pets.filter(p => p.state === 'battle').length, 1);
      assert.equal(bag.pets.filter(p => p.state === 'standby').length, 4);
      assert.equal(bag.pets.length, 24);
      send({ t: 'PetRename', slot: 23, name: '第四页测试宠' });
      bag = await wait('Pets');
      assert.equal(bag.pets.find(p => value(p, 'slot') === 23).freeName, '第四页测试宠');
      for (const slot of [0, 6, 12, 18, 23]) {
        await new Promise(resolve => setTimeout(resolve, 60));
        await gm(`/petai ${slot} 10000`);
      }
      await gm('/heal');
      console.log('Verified 24 pets, capacity limit, four standby across pages, slot 23 primary and rename.');
    } else if (mode === 'raptors') {
      const selected = process.argv.slice(3).map(Number);
      const allowed = new Set([350, 351, 352, 353, 1644, 1645, 1646, 1647]);
      assert.equal(selected.length, 5);
      assert.equal(new Set(selected).size, 5);
      assert.ok(selected.every(id => allowed.has(id)));
      assert.equal(bag.pets?.length ?? 0, 0, 'Grant fixture must be empty');
      for (const enemy of selected) await gm(`/pet ${enemy} 1`);
      messages.splice(0, messages.length);
      for (let slot = 0; slot < 5; slot++) {
        send({ t: 'PetState', slot, state: slot === 0 ? 'battle' : 'standby' });
        bag = await wait('Pets');
      }
      assert.equal(bag.pets.length, 5);
      assert.ok(bag.pets.every(pet => pet.level === 1));
      console.log('Generated level-1 raptors:', JSON.stringify(bag.pets.map(pet => ({ slot: value(pet, 'slot'), name: pet.name, level: pet.level, enemy: pet.ext.enemyId }))));
    } else if (mode === 'setup') {
      await gm('/lv 20');
      for (let i = bag.pets?.length ?? 0; i < 5; i++) await gm(`/pet ${i % 2 ? 1610 : 353} 20`);
      for (let i = 0; i < 5; i++) await gm(`/petai ${i} 10000`);
      await gm('/heal');
      messages.splice(0, messages.length);
      for (let slot = 0; slot < 5; slot++) {
        send({ t: 'PetState', slot, state: slot === 0 ? 'battle' : 'standby' });
        bag = await wait('Pets');
      }
      assert.equal(bag.pets.length, 5);
      console.log('Prepared five distinct inventory slots for solo combat.');
    } else if (mode === 'dump') {
      console.log(JSON.stringify(bag.pets.map(pet => ({ slot: value(pet, 'slot'), name: pet.name, state: pet.state, level: pet.level,
        loyalty: pet.loyalty, rideable: pet.rideable, rideInfo: pet.rideInfo, sprite: pet.sprite })), null, 1));
    } else if (mode === 'six') {
      // 宠物栏 6 格：最多 5 只参战 + 1 只骑宠
      for (let i = bag.pets?.length ?? 0; i < 6; i++) await gm(`/pet ${i % 2 ? 1610 : 353} 20`);
      for (let i = 0; i < 6; i++) await gm(`/petai ${i} 10000`);
      await gm('/heal');
      messages.splice(0, messages.length);
      send({ t: 'PetState', slot: 0, state: 'rest' }); // 借一次状态变更取最新的宠物栏快照
      bag = await wait('Pets');
      assert.equal(bag.pets.length, 6, `宠物栏应放得下 6 只：${JSON.stringify(bag.pets.map(pet => pet.name))}`);
      console.log('Bag holds six pets:', JSON.stringify(bag.pets.map(pet => ({ slot: value(pet, 'slot'), name: pet.name, rideable: pet.rideable, rideInfo: pet.rideInfo }))));
      messages.splice(0, messages.length);
      for (let slot = 0; slot < 6; slot++) {
        send({ t: 'PetState', slot, state: 'rest' });
        bag = await wait('Pets');
      }
      for (let slot = 0; slot < 6; slot++) {
        send({ t: 'PetState', slot, state: 'standby' });
        bag = await wait('Pets');
      }
      const deployed = bag.pets.filter(pet => pet.state === 'standby' || pet.state === 'battle');
      assert.equal(deployed.length, 5, `最多 5 只参战：${JSON.stringify(bag.pets.map(pet => pet.state))}`);
      console.log('Standby capped at five; sixth stays', bag.pets.find(pet => value(pet, 'slot') === 5).state);
      send({ t: 'GmCommand', text: '/encount 1 20' });
      const start = await wait('BattleStart');
      assert.equal(start.petLimit, 5);
      const pets = start.fighters.filter(fighter => value(fighter, 'ownerSlot') === value(start, 'mySlot') && value(fighter, 'petSlot') >= 0);
      assert.equal(pets.length, 5, JSON.stringify(start.fighters));
      console.log('Solo battle deploys five pets out of six bag slots.');
    } else if (mode === 'ride') {
      // 6 格 = 最多 5 只参战 + 1 只骑宠：第 6 格放一只骑得上、但不该参战的宠物
      for (let i = bag.pets?.length ?? 0; i < 6; i++) await gm(`/pet ${i % 2 ? 1610 : 353} 20`);
      await gm('/petdel 5'); // 腾出最后一格
      await gm('/pet 331 20'); // 布林帖斯：人物形象 100000 不用骑乘书就能骑
      for (let i = 0; i < 6; i++) await gm(`/petai ${i} 10000`);
      await gm('/heal');
      messages.splice(0, messages.length);
      send({ t: 'PetState', slot: 0, state: 'rest' });
      bag = await wait('Pets');
      assert.equal(bag.pets.length, 6);
      const mount = bag.pets.find(pet => value(pet, 'slot') === 5);
      assert.equal(mount.sprite, 100352, JSON.stringify(mount));
      assert.equal(mount.rideable, true, `第 6 格应骑得上：${JSON.stringify(mount)}`);
      console.log('Ride candidate:', JSON.stringify({ name: mount.name, sprite: mount.sprite, loyalty: mount.loyalty, rideInfo: mount.rideInfo }));
      for (let slot = 0; slot < 6; slot++) {
        send({ t: 'PetState', slot, state: 'rest' });
        bag = await wait('Pets');
      }
      for (let slot = 0; slot < 5; slot++) {
        send({ t: 'PetState', slot, state: 'standby' });
        bag = await wait('Pets');
      }
      messages.splice(0, messages.length);
      send({ t: 'PetRide', slot: 5 });
      bag = await wait('Pets');
      assert.equal(value(bag, 'ride'), 5, `应骑上第 6 格：${JSON.stringify(bag.pets.map(pet => pet.state))}`);
      assert.equal(bag.pets.find(pet => value(pet, 'slot') === 5).state, 'ride');
      console.log('Mounted slot 6; states:', JSON.stringify(bag.pets.map(pet => [value(pet, 'slot'), pet.state])));
      send({ t: 'GmCommand', text: '/encount 1 20' });
      const start = await wait('BattleStart');
      assert.equal(start.petLimit, 5);
      const pets = start.fighters.filter(fighter => value(fighter, 'ownerSlot') === value(start, 'mySlot') && value(fighter, 'petSlot') >= 0);
      assert.equal(pets.length, 5, JSON.stringify(start.fighters));
      assert.ok(!pets.some(pet => value(pet, 'petSlot') === 5), `骑宠不该参战：${JSON.stringify(start.fighters)}`);
      console.log('Ride pet stays out of battle; five battle pets deployed.');
      const petInfo = new Map(bag.pets.map(pet => [value(pet, 'slot'), pet]));
      const enemy = start.fighters.find(fighter => value(fighter, 'slot') >= 10 && fighter.hp > 0);
      if (start.surprise === 2) await wait('BattleTurn');
      let end = null;
      for (let n = 0; n < 20 && !end; n++) {
        send({ t: 'BattleCommand', kind: 'guard', target: -1, item: -1 });
        for (const pet of pets.filter(pet => pet.hp > 0)) {
          const attack = petInfo.get(value(pet, 'petSlot')).skills.find(skill => skill.func === 'PETSKILL_NormalAttack');
          send({ t: 'BattlePetCommand', slot: pet.slot, skill: value(attack, 'slot'), target: enemy.slot });
        }
        const next = await wait(['BattleTurn', 'BattleEnd']);
        if (next.t === 'BattleEnd') end = next;
        else for (const event of next.events) {
          const target = pets.find(pet => pet.slot === value(event, 'target'));
          if (target && event.hp !== undefined) target.hp = event.hp;
          if (target && event.dead) target.hp = 0;
        }
      }
      assert.ok(end, '战斗应结束');
      await wait('Pets', () => true, 3000).catch(() => null); // 战斗结算会再推一次宠物栏
      let dismounted = null;
      for (let attempt = 0; attempt < 5 && !dismounted; attempt++) {
        messages.splice(0, messages.length);
        send({ t: 'PetRide', slot: -1 });
        dismounted = await wait('Pets', message => value(message, 'ride') === -1, 2000).catch(() => null);
      }
      assert.ok(dismounted, '应下马');
      bag = dismounted;
      console.log('Dismounted; sixth slot back to', bag.pets.find(pet => value(pet, 'slot') === 5).state);
    } else if (mode === 'mecha') {
      // 人物 140 级 + 机暴骑乘学习同意书（道具 20296）+ 一只 100 级机暴（忠诚 100），骑上后不参战
      await gm('/lv 140');
      await gm('/petdel 5'); // 腾出第 6 格
      await gm('/pet 353 100'); // 100 级帖拉所伊朵（机暴）
      await gm('/petai 5 10000'); // 忠诚度 100
      await gm('/heal');
      messages.splice(0, messages.length);
      await gm('/item 20296 1'); // 机暴骑乘学习同意书
      const inv = await wait('Inventory', message => message.items?.some(item => item.id === 20296));
      const book = inv.items.find(item => item.id === 20296);
      messages.splice(0, messages.length);
      send({ t: 'ItemUse', slot: book.slot, target: 0 });
      const learned = await wait('ChatMsg', message => message.text.includes('学习了新的骑宠'));
      console.log('Licence:', learned.text);
      messages.splice(0, messages.length);
      send({ t: 'PetState', slot: 0, state: 'rest' });
      bag = await wait('Pets');
      const mount = bag.pets.find(pet => value(pet, 'slot') === 5);
      assert.equal(mount.name, '帖拉所伊朵');
      assert.equal(mount.level, 100, `应 100 级：${JSON.stringify(mount)}`);
      assert.equal(mount.loyalty, 100, `忠诚度应 100：${JSON.stringify(mount)}`);
      assert.equal(mount.rideable, true, mount.rideInfo);
      assert.equal(mount.rideInfo, 'ok', mount.rideInfo);
      console.log('Lv100 机暴:', JSON.stringify({ level: mount.level, loyalty: mount.loyalty, hp: mount.hp, maxHp: mount.maxHp, rideInfo: mount.rideInfo }));
      for (let slot = 0; slot < 6; slot++) {
        send({ t: 'PetState', slot, state: 'rest' });
        bag = await wait('Pets');
      }
      for (let slot = 0; slot < 5; slot++) {
        send({ t: 'PetState', slot, state: 'standby' });
        bag = await wait('Pets');
      }
      messages.splice(0, messages.length);
      send({ t: 'PetRide', slot: 5 });
      bag = await wait('Pets', message => value(message, 'ride') === 5, 4000).catch(() => null);
      if (!bag) {
        console.log('第一次没挂上，收到的消息：', JSON.stringify(messages.slice(-8)));
        messages.splice(0, messages.length);
        send({ t: 'PetRide', slot: 5 });
        bag = await wait('Pets', message => value(message, 'ride') === 5, 4000);
      }
      console.log('Mounted Lv100 机暴; states:', JSON.stringify(bag.pets.map(pet => [value(pet, 'slot'), pet.state])));
      send({ t: 'GmCommand', text: '/encount 1 20' });
      const start = await wait('BattleStart');
      assert.equal(start.petLimit, 5);
      const pets = start.fighters.filter(fighter => value(fighter, 'ownerSlot') === value(start, 'mySlot') && value(fighter, 'petSlot') >= 0);
      assert.equal(pets.length, 5, JSON.stringify(start.fighters));
      assert.ok(!pets.some(pet => value(pet, 'petSlot') === 5), `骑宠不该参战：${JSON.stringify(start.fighters)}`);
      console.log('Lv100 ride pet stays out of battle; five battle pets deployed.');
      const petInfo = new Map(bag.pets.map(pet => [value(pet, 'slot'), pet]));
      const enemy = start.fighters.find(fighter => value(fighter, 'slot') >= 10 && fighter.hp > 0);
      if (start.surprise === 2) await wait('BattleTurn');
      let end = null;
      for (let n = 0; n < 20 && !end; n++) {
        send({ t: 'BattleCommand', kind: 'guard', target: -1, item: -1 });
        for (const pet of pets.filter(pet => pet.hp > 0)) {
          const attack = petInfo.get(value(pet, 'petSlot')).skills.find(skill => skill.func === 'PETSKILL_NormalAttack');
          send({ t: 'BattlePetCommand', slot: pet.slot, skill: value(attack, 'slot'), target: enemy.slot });
        }
        const next = await wait(['BattleTurn', 'BattleEnd']);
        if (next.t === 'BattleEnd') end = next;
        else for (const event of next.events) {
          const target = pets.find(pet => pet.slot === value(event, 'target'));
          if (target && event.hp !== undefined) target.hp = event.hp;
          if (target && event.dead) target.hp = 0;
        }
      }
      assert.ok(end, '战斗应结束');
      console.log('Battle finished:', end.result, JSON.stringify(end.pets?.map(pet => [pet.name, pet.level, pet.exp])));
    } else if (mode === 'fixture') {
      // 在空的发放员身上造出要 transplant 的东西：1 级白虎 + 1 级机暴（忠诚 100）和两张骑乘学习同意书
      assert.equal(bag.pets?.length ?? 0, 0, '发放员的宠物栏应是空的');
      await gm('/pet 1610 1'); // 佩露夏（白虎）
      await gm('/pet 353 1'); // 帖拉所伊朵（机暴）
      await gm('/petai 0 10000');
      await gm('/petai 1 10000');
      await gm('/heal');
      await gm('/item 26017 1'); // 白虎骑乘学习同意书
      await gm('/item 20296 1'); // 机暴骑乘学习同意书
      const inv = await wait('Inventory', message => [26017, 20296].every(id => message.items?.some(item => item.id === id)));
      console.log('Fixture items:', JSON.stringify(inv.items.filter(item => [26017, 20296].includes(item.id)).map(item => ({ slot: item.slot, id: item.id, name: item.name }))));
      messages.splice(0, messages.length);
      send({ t: 'PetState', slot: 0, state: 'rest' });
      bag = await wait('Pets');
      console.log('Fixture pets:', JSON.stringify(bag.pets.map(pet => ({ slot: value(pet, 'slot'), name: pet.name, level: pet.level, loyalty: pet.loyalty, sprite: pet.sprite }))));
    } else if (mode === 'lineup') {
      const count = Number(process.argv[3] ?? 5);
      const standbyOnly = process.argv[4] === 'standby';
      assert.ok(Number.isInteger(count) && count >= 0 && count <= 5);
      for (let slot = 0; slot < 5; slot++) {
        send({ t: 'PetState', slot, state: 'rest' });
        await wait('Pets');
      }
      for (let slot = 0; slot < count; slot++) {
        send({ t: 'PetState', slot, state: slot === 0 && !standbyOnly ? 'battle' : 'standby' });
        await wait('Pets');
      }
      await gm('/heal');
      send({ t: 'GmCommand', text: '/encount 1 20' });
      const start = await wait('BattleStart');
      assert.equal(start.petLimit, 5);
      assert.equal(start.speed, 400);
      const pets = start.fighters.filter(fighter => value(fighter, 'ownerSlot') === value(start, 'mySlot') && value(fighter, 'petSlot') >= 0);
      assert.equal(pets.length, count, JSON.stringify(start));
      assert.deepEqual(pets.map(pet => value(pet, 'petSlot')).sort((a, b) => a - b), Array.from({ length: count }, (_, i) => i));
      console.log(`Verified ${count} pets in solo combat; standby-only=${standbyOnly}; resting pets excluded.`);
    } else if (mode === 'quick') {
      const store = new Map();
      globalThis.localStorage = { getItem: key => store.get(key) ?? null, setItem: (key, val) => store.set(key, val) };
      globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: text => ({ width: text.length * 14 }) }) }) };
      const { BattleScreen } = await import('../stoneage-web-src/client/src/battle.ts');
      const { defaultAi } = await import('../stoneage-web-src/client/src/ai.ts');
      const { AiMemory } = await import('../stoneage-web-src/client/src/aismart.ts');
      const { fillDefaults } = await import('../stoneage-web-src/client/src/proto.gen.ts');
      await gm('/heal');
      for (let slot = 0; slot < 5; slot++) {
        send({ t: 'PetState', slot, state: slot === 0 ? 'battle' : 'standby' });
        bag = await wait('Pets');
      }
      bag = fillDefaults(bag);
      const settings = defaultAi();
      settings.escape = false;
      settings.first = settings.then = settings.petFirst = settings.petThen = { kind: 'guard', name: '', target: 'self' };
      let screen, result, turns = 0, lastTurnAt = performance.now(), maxGap = 0, faults = [];
      const memory = new AiMemory('quick-smoke');
      const receive = ev => {
        const m = fillDefaults(JSON.parse(String(ev.data)));
        if (m.t === 'Error') faults.push(m);
        if (m.t === 'BattleStart') {
          assert.equal(m.speed, 400);
          assert.equal(m.fighters.filter(f => f.ownerSlot === m.mySlot && f.petSlot >= 0).length, 5);
          screen = new BattleScreen({
            ui: { texts: [], box: () => {} }, assets: { anim: () => null }, root: '',
            send: (kind, target, item = -1) => send({ t: 'BattleCommand', kind, target, item }),
            sendPet: (slot, skill, target) => send({ t: 'BattlePetCommand', slot, skill, target }),
            sendHelp: () => {}, captured: () => {}, pets: () => bag,
            inventory: () => ({ t: 'Inventory', items: [], gold: 0 }), chat: () => {},
            auto: () => true, quick: () => true, names: () => false,
            aiSettings: () => settings, aiMemory: () => memory, myAtk: () => 100, place: () => [2000, 0, 0],
            finish: end => { result = end; },
          }, m);
        }
        if (m.t === 'BattleTurn') {
          const now = performance.now(); maxGap = Math.max(maxGap, now - lastTurnAt); lastTurnAt = now;
          turns = m.turn;
          screen.onTurn(m);
          if (turns >= 20) settings.then = settings.petThen = { kind: 'attack', name: '', target: 'enemy' };
        }
        if (m.t === 'BattleEnd') screen.onEnd(m);
        if (m.t === 'Pets') bag = m;
      };
      ws.addEventListener('message', receive);
      const tick = setInterval(() => { if (screen && !result) screen.quickFrame(performance.now()); }, 16);
      try {
        send({ t: 'GmCommand', text: '/encount 1 1' });
        await wait('BattleStart');
        const started = performance.now();
        while (!result && !faults.length && performance.now() - started < 20000) {
          await new Promise(resolve => setTimeout(resolve, 50));
        }
        assert.deepEqual(faults, [], `Turn ${turns}: commands were rejected`);
        assert.ok(result, `Quick battle stalled at turn ${turns}`);
        assert.equal(result.result, 'win');
        assert.ok(turns >= 20);
        assert.ok(maxGap < 2000, `Round delay ${maxGap}ms`);
        console.log(JSON.stringify({ turns, result: result.result, maxGapMs: Math.round(maxGap), durationMs: Math.round(performance.now() - started), errors: faults.length }));
      } finally {
        clearInterval(tick);
        ws.removeEventListener('message', receive);
      }
      await gm('/heal');
    } else if (mode === 'rates') {
      send({ t: 'StayEncount', on: false });
      send({ t: 'AutoBattle', on: false });
      await gm('/warp 100 600 450');
      await gm('/heal');
      const petInfo = new Map(bag.pets.map(pet => [value(pet, 'slot'), pet]));
      let seen = 0;
      for (let i = 0; i < 12; i++) {
        await new Promise(resolve => setTimeout(resolve, 100));
        messages.splice(0, messages.length);
        send({ t: 'GmCommand', text: '/encount' });
        const start = await wait('BattleStart');
        const enemies = start.fighters.filter(f => value(f, 'slot') >= 10 && f.hp > 0);
        assert.ok(enemies.length > 0 && enemies.length <= 2);
        assert.ok(enemies.every(f => f.level === 1), JSON.stringify(enemies));
        seen += enemies.length;
        const me = value(start, 'mySlot');
        const pets = start.fighters.filter(f => value(f, 'ownerSlot') === me && value(f, 'petSlot') >= 0);
        assert.equal(pets.length, 5);
        if (start.surprise === 2) await wait('BattleTurn');
        for (let round = 0; round < 10 && !messages.some(m => m.t === 'BattleEnd'); round++) {
          send({ t: 'BattleCommand', kind: 'attack', target: enemies[0].slot, item: -1 });
          for (const pet of pets) {
            const attack = petInfo.get(value(pet, 'petSlot')).skills.find(s => s.func === 'PETSKILL_NormalAttack');
            assert.ok(attack);
            send({ t: 'BattlePetCommand', slot: pet.slot, skill: value(attack, 'slot'), target: enemies[0].slot });
          }
          const event = await wait(['BattleTurn', 'BattleEnd']);
          if (event.t === 'BattleEnd') {
            messages.push(event);
            break;
          }
          await new Promise(resolve => setTimeout(resolve, 100));
        }
        const end = await wait('BattleEnd');
        assert.equal(end.result, 'win');
      }
      await gm('/warp 1000 47 82');
      await gm('/heal');
      console.log(JSON.stringify({ battles: 12, levelOneEnemies: seen, allLevelOne: true, activePets: 5, carriedPets: bag.pets.length }));
    } else if (mode === 'combat') {
      const petInfo = new Map(bag.pets.map(pet => [value(pet, 'slot'), pet]));
      send({ t: 'GmCommand', text: '/encount 1 20' });
      const start = await wait('BattleStart');
      assert.equal(start.petLimit, 5);
      assert.equal(start.speed, 400);
      const me = value(start, 'mySlot');
      const enemy = start.fighters.find(fighter => value(fighter, 'slot') >= 10 && fighter.hp > 0);
      assert.ok(enemy, 'Missing live enemy');
      const pets = start.fighters.filter(fighter => value(fighter, 'ownerSlot') === me && value(fighter, 'petSlot') >= 0);
      assert.equal(pets.length, 5, JSON.stringify(start));
      assert.equal(new Set(pets.map(pet => value(pet, 'slot'))).size, 5);
      assert.equal(new Set(pets.map(pet => value(pet, 'petSlot'))).size, 5);
      console.log('BattleStart: one player plus five individually mapped pets, 4x animation.');
      if (start.surprise === 2) await wait('BattleTurn');
      messages.splice(0, messages.length);
      send({ t: 'BattleCommand', kind: 'guard', target: -1, item: -1 });
      const defend = pet => {
        const info = petInfo.get(value(pet, 'petSlot'));
        const skill = info.skills.find(skill => skill.func === 'PETSKILL_NormalGuard');
        assert.ok(skill, `Missing guard skill for ${info.name}`);
        send({ t: 'BattlePetCommand', slot: pet.slot, skill: value(skill, 'slot'), target: pet.slot });
      };
      pets.slice(0, 4).forEach(defend);
      send({ t: 'BattlePetCommand', slot: 10, skill: 0, target: me });
      send({ t: 'Ping', seq: 42 });
      await wait('Pong', message => message.seq === 42);
      assert.equal(messages.some(message => message.t === 'BattleTurn'), false, 'Turn resolved before fifth pet command');
      defend(pets[4]);
      const first = await wait('BattleTurn');
      const defended = new Set(first.events.filter(event => event.kind === 'guard').map(event => value(event, 'actor')));
      for (const pet of pets) assert.ok(defended.has(pet.slot), `Pet ${pet.slot} did not independently guard: ${JSON.stringify(first)}`);
      console.log('All five pets independently executed Guard; foreign slot rejected; final command gates the turn.');
      let turn = first;
      let result = null;
      for (let n = 0; n < 20 && !messages.some(message => message.t === 'BattleEnd'); n++) {
        for (const event of turn.events) {
          const actor = pets.find(pet => pet.slot === value(event, 'actor'));
          const target = pets.find(pet => pet.slot === value(event, 'target'));
          if (target && event.hp !== undefined) target.hp = event.hp;
          if (target && event.dead) target.hp = 0;
          if (actor && ['leave', 'flee'].includes(event.kind)) actor.hp = 0;
        }
        send({ t: 'BattleCommand', kind: 'guard', target: -1, item: -1 });
        for (const pet of pets.filter(pet => pet.hp > 0)) {
          const info = petInfo.get(value(pet, 'petSlot'));
          const attack = info.skills.find(skill => skill.func === 'PETSKILL_NormalAttack');
          assert.ok(attack);
          send({ t: 'BattlePetCommand', slot: pet.slot, skill: value(attack, 'slot'), target: enemy.slot });
        }
        turn = await wait(['BattleTurn', 'BattleEnd']);
        if (turn.t === 'BattleEnd') {
          result = turn;
          break;
        }
      }
      const end = result ?? await wait('BattleEnd');
      assert.equal(end.result, 'win', JSON.stringify(end));
      const battleResults = end.pets.filter(pet => value(pet, 'slot') !== bag.ride);
      assert.equal(battleResults.length, 5, JSON.stringify(end));
      assert.deepEqual(new Set(battleResults.map(pet => value(pet, 'slot'))), new Set(pets.map(pet => value(pet, 'petSlot'))));
      assert.equal(new Set(end.pets.map(pet => value(pet, 'slot'))).size, end.pets.length);
      console.log('BattleEnd: all five fighting pets received separate results; riding pet may also gain experience.', JSON.stringify(end.pets));
      await gm('/heal');
    } else if (mode === 'daily' || mode === 'dailycap') {
      // 渔村（2000）巫女：每天可领 100 万石币（参数 DailyGold），买 / 卖照旧
      const pause = () => new Promise(resolve => setTimeout(resolve, 700)); // 领石币要查库，服务端 500ms 内只查一次
      if (mode === 'dailycap') await gm('/gold 1000000');
      else await gm('/gold 0');
      await gm('/warp 2000 67 63');
      const appear = await wait('ObjAppear', message => message.objs?.some(obj => obj.name === '巫女' && obj.x === 67 && obj.y === 62));
      const npc = appear.objs.find(obj => obj.name === '巫女' && obj.x === 67 && obj.y === 62);
      console.log('巫女:', JSON.stringify({ id: npc.id, x: npc.x, y: npc.y, sprite: npc.sprite }));
      const openMenu = async () => {
        messages.splice(0, messages.length);
        send({ t: 'Talk', id: npc.id });
        const menu = await wait('NpcWindow', message => message.kind === 'select');
        assert.equal(menu.seq, 247, JSON.stringify(menu));
        return menu;
      };
      const claim = async menu => {
        await pause();
        messages.splice(0, messages.length);
        send({ t: 'NpcWindowReply', id: npc.id, seq: menu.seq, button: 0, data: '1' });
        return await wait('NpcWindow', message => message.kind === 'message');
      };
      const menu = await openMenu();
      console.log('选单:', JSON.stringify(menu.text));
      const first = await claim(menu);
      console.log('第一次领取:', JSON.stringify(first.text));
      if (mode === 'dailycap') {
        assert.match(first.text, /已经满了/);
        console.log('石币已满时不发钱、也不占当天的额度');
        await gm('/gold 0');
        const retry = await claim(await openMenu());
        assert.match(retry.text, /领取了 1000000 石币/);
        assert.equal((await wait('Inventory')).gold, 1000000);
        console.log('花掉之后当天还能领:', JSON.stringify(retry.text));
        await gm('/gold 0'); // 发放员只是测试用，别留钱在身上
      } else {
        const inventory = await wait('Inventory');
        assert.match(first.text, /领取了 1000000 石币/);
        assert.equal(inventory.gold, 1000000);
        console.log('身上石币:', inventory.gold);
        const again = await claim(await openMenu());
        assert.match(again.text, /今天已经领过/);
        console.log('同一天再领:', JSON.stringify(again.text));
        messages.splice(0, messages.length);
        send({ t: 'NpcWindowReply', id: npc.id, seq: again.seq, button: 1, data: '' });
        const reopened = await wait('NpcWindow', message => message.kind === 'select');
        messages.splice(0, messages.length);
        send({ t: 'NpcWindowReply', id: npc.id, seq: reopened.seq, button: 0, data: '2' });
        const buy = await wait('ShopWindow', message => message.mode === 'buy');
        console.log('买的东西还在:', JSON.stringify(buy.items?.map(item => item.name)));
      }
    } else if (mode === 'green') {
      // 给发放员加一只 1 级绿斑虎（敌人 3007）、忠诚 100，供正式端存档照抄
      const slot = bag.pets?.length ?? 0;
      await gm('/pet 3007 1');
      await gm(`/petai ${slot} 10000`);
      await gm('/heal');
      messages.splice(0, messages.length);
      send({ t: 'PetState', slot: 0, state: 'rest' });
      bag = await wait('Pets');
      console.log(JSON.stringify(bag.pets.map(pet => ({ slot: value(pet, 'slot'), name: pet.name, level: pet.level, loyalty: pet.loyalty, sprite: pet.sprite })), null, 1));
    } else if (mode === 'beluka') {
      // 给发放员加一只 1 级贝鲁卡（敌人 307）、忠诚 100，供正式端存档照抄
      const slot = bag.pets?.length ?? 0;
      await gm('/pet 307 1');
      await gm(`/petai ${slot} 10000`);
      await gm('/heal');
      messages.splice(0, messages.length);
      send({ t: 'PetState', slot: 0, state: 'rest' });
      bag = await wait('Pets');
      console.log(JSON.stringify(bag.pets.map(pet => ({ slot: value(pet, 'slot'), name: pet.name, level: pet.level, loyalty: pet.loyalty, sprite: pet.sprite })), null, 1));
    } else if (mode === 'show') {
      // 登入后直接看服务端推来的宠物栏（验证存档里的 pets JSON）
      console.log(JSON.stringify(bag.pets.map(pet => ({ slot: value(pet, 'slot'), name: pet.name, level: pet.level,
        loyalty: pet.loyalty, sprite: pet.sprite, rideable: pet.rideable, rideInfo: pet.rideInfo })), null, 1));
    } else if (mode === 'walk') {
      // 验证 rules.walkSpeed：EnterFloor.step 是客户端每走一格的毫秒数（原版 260）；按这个节奏发 Move 应全部被接受，比它快才被限流
      const enter = lastEnter;
      assert.ok(enter && enter.step > 0, `EnterFloor 应带 step：${JSON.stringify(enter)}`);
      const MOVE = [[-1, 1], [-1, 0], [-1, -1], [0, -1], [1, -1], [1, 0], [1, 1], [0, 1]];
      let pos = { x: enter.x, y: enter.y };
      const stepOnce = async (dir, gap) => {
        messages.splice(0, messages.length);
        send({ t: 'Move', x: pos.x, y: pos.y, dir });
        await new Promise(resolve => setTimeout(resolve, gap));
        if (messages.some(message => message.t === 'BattleStart')) throw new Error('测试中途遇敌，换个不会遇敌的位置再试');
        const correct = messages.find(message => message.t === 'PosCorrect');
        if (correct) { pos = { x: correct.x, y: correct.y }; return false; }
        pos = { x: pos.x + MOVE[dir][0], y: pos.y + MOVE[dir][1] };
        return true;
      };
      let pair = -1;
      for (let d = 0; d < 8 && pair < 0; d++) {
        if (await stepOnce(d, 400) && await stepOnce((d + 4) % 8, 400)) pair = d; // 找两格可以来回走的
      }
      assert.ok(pair >= 0, '找不到可以来回走的两格');
      const run = async (gap, steps) => {
        let rejected = 0;
        for (let i = 0; i < steps; i++) if (!await stepOnce(i % 2 ? (pair + 4) % 8 : pair, gap)) rejected++;
        return rejected;
      };
      await new Promise(resolve => setTimeout(resolve, 1000)); // 让步频令牌回满
      const atStep = await run(enter.step, 20);
      await new Promise(resolve => setTimeout(resolve, 1000));
      const faster = await run(Math.max(50, enter.step - 60), 20);
      console.log(JSON.stringify({ step: enter.step, rejectedAtStep: atStep, rejectedFaster: faster }));
      assert.equal(atStep, 0, '按客户端步长走不应被服务端限流');
      assert.ok(faster > 0, '比步长更快应被限流（说明服务端的步频限制确实跟着 walkSpeed 缩放）');
    } else {
      throw new Error(`Unknown mode ${mode}`);
    }
  }
  await new Promise(resolve => setTimeout(resolve, 1200)); // 服务端每秒限 40 条，等额度回满再登出
  send({ t: 'Logout' });
  await wait('CharListResult');
} finally {
  ws.close();
}
