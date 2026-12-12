import assert from "node:assert/strict";
import { test, mock } from "node:test";
import { BattleScreen, type BattleHost } from "../src/battle.ts";
import { AiMemory, smartChoose, type SmartContext, type SmartFighter } from "../src/aismart.ts";
import { defaultAi, type AiSettings } from "../src/ai.ts";
import { PetWindow } from "../src/pets.ts";
import type { BattleEvent, BattleFighter, PetInfo, PetSkill, S2CPets } from "../src/proto.gen.ts";

const storage = new Map<string, string>();
Object.defineProperty(globalThis, "localStorage", { configurable: true, value: {
  getItem: (key: string) => storage.get(key) ?? null,
  setItem: (key: string, value: string) => storage.set(key, value),
} });
Object.defineProperty(globalThis, "document", { configurable: true, value: {
  createElement: () => ({ getContext: () => ({ measureText: (s: string) => ({ width: s.length * 14 }) }) }),
} });
mock.method(globalThis, "fetch", async () => new Response(new ArrayBuffer(804)));

function skill(slot: number, target = 1, func = "PETSKILL_NormalAttack"): PetSkill {
  return { slot, id: slot + 1, name: `技能${slot}`, memo: "", field: 1, target, func, option: "" };
}
function pet(slot: number, state = "standby"): PetInfo {
  return { slot, state, name: `宠物${slot}`, freeName: "", sprite: 100000, level: 20, exp: 0, nextExp: 1,
    hp: 1000, maxHp: 1000, atk: 100, def: 30, agi: 30, loyalty: 100, attrs: [100, 0, 0, 0], trans: 0,
    maxSkill: 7, skills: [skill(0), skill(1, 0, "PETSKILL_NormalGuard"), skill(slot + 2)],
    canRename: true, rideable: false, items: [], guard: false, rideInfo: "no",
    ext: { rank: 0, getLevel: 1, enemyId: 0, alloc: [], std: [], grow: [], real: [], init: [], resist: [], critical: 0, counter: 0, rare: 0, vai: 0, magic: [] } };
}
function fighter(slot: number, ownerSlot = -1, petSlot = -1): BattleFighter {
  return { slot, ownerSlot, petSlot, name: ownerSlot < 0 ? `人物${slot}` : `宠物${petSlot}`, sprite: 100000, level: 20,
    hp: 1000, maxHp: 1000, mp: 100, maxMp: 100, rideName: "", rideLevel: 0, rideHp: 0, rideMaxHp: 0, fallSprite: 0 };
}
function event(kind: string, actor: number, target: number, fields: Partial<BattleEvent> = {}): BattleEvent {
  return { kind, actor, target, result: "", damage: 0, hp: 1000, dead: false, ok: true, skill: "", status: 0,
    guardian: -1, combo: false, actorHp: 1000, mpDamage: 0, guarded: false, petDamage: 0, rideHp: 0, fall: false,
    effect: 0, actorMp: 100, shoot: 0, fly: 0, name: "", sprite: 100000, level: 20, maxHp: 1000, att: "",
    ownerSlot: -1, petSlot: -1, ...fields };
}
const slots = [8, 5, 9, 6, 7];
const duoSlots = [[5, 7, 9, 3], [6, 8, 2, 4]];
function duoFighters(): BattleFighter[] {
  return [fighter(0), fighter(1), ...duoSlots.flatMap((slots, owner) => slots.map((slot, i) => fighter(slot, owner, i))), fighter(10)];
}
function setup(options: { auto?: boolean; quick?: boolean; me?: number; fighters?: BattleFighter[]; petLimit?: number; solo?: boolean; pvp?: boolean; watch?: boolean; pets?: PetInfo[]; settings?: AiSettings } = {}) {
  const me = options.me ?? 0;
  let auto = options.auto ?? false;
  let click = "";
  const texts: { x: number; y: number; text: string }[] = [];
  const hits: string[] = [];
  const ui = {
    texts: [], mouse: { x: 0, y: 0, rightClicked: false }, bottomLine: "",
    text: (x: number, y: number, text: string, _color?: string, id?: string) => { texts.push({ x, y, text }); return id === click; },
    image: (_image: number, _x: number, _y: number, _id?: string) => true,
    imagePart: () => {},
    hitBox: (_x: number, _y: number, _x1: number, _y1: number, id: string) => { hits.push(id); return id === click; },
    clicked: (id: string) => id === click, hovered: () => false,
    box: () => {}, window: () => {},
  };
  const pets: S2CPets = { t: "Pets", battle: 2, ride: -1, pets: options.pets ?? Array.from({ length: 5 }, (_, i) => pet(i, i === 2 ? "battle" : "standby")) };
  const commands: [string, number, number | undefined][] = [];
  const petCommands: [number, number, number][] = [];
  const settings = options.settings ?? defaultAi();
  settings.escape = false;
  const memory = new AiMemory(`test-${me}`);
  const host: BattleHost = {
    ui: ui as any, assets: { anim: () => null, image: () => null, tile: () => undefined } as any, root: "https://test.invalid/",
    sendHelp: () => {}, captured: () => {},
    send: (kind, target, item) => commands.push([kind, target, item]),
    sendPet: (slot, skill, target) => petCommands.push([slot, skill, target]),
    pets: () => pets, inventory: () => ({ t: "Inventory", items: [], gold: 0 } as any), chat: () => {}, auto: () => auto,
    aiSettings: () => settings, aiMemory: () => memory, myAtk: () => 100, place: () => [1, 0, 0],
    finish: () => {}, quick: () => !!options.quick, names: () => true,
  };
  const screen = new BattleScreen(host, { t: "BattleStart", field: 0, mySlot: me, turnTime: 30000, surprise: 0,
    fighters: options.fighters ?? [fighter(me), ...slots.map((slot, i) => fighter(slot, me, i)), fighter(10)],
    pvp: !!options.pvp, event: false, watch: !!options.watch, speed: 400, petLimit: options.petLimit ?? (options.solo === false ? 1 : 5) });
  // 测试实际队列与事件播放，不另造一份队列实现。
  const b = screen as any;
  b.queue = []; b.tiles = new Uint16Array(0); b.vnow = 100;
  const open = (now = 100) => b.openMenu(now);
  const play = () => {
    let now = 100;
    while (b.queue.length && now < 100000) {
      if (b.queue[0](now)) b.queue.shift(); else now += 100;
    }
    assert.equal(b.queue.length, 0, "动画队列应能播完");
  };
  return { b, screen, host, pets, commands, petCommands, memory, settings, texts, hits, open, play,
    click: (id: string) => { click = id; }, auto: (on: boolean) => { auto = on; } };
}

test("智能补血按身份判断队友优先级，不把后排宠物当成人物", () => {
  for (const petSlot of [2, 3, 4, 5, 9]) {
    const fighters = new Map<number, SmartFighter>();
    for (const [slot, hp, maxHp, player] of [[0, 1000, 1000, true], [1, 25, 100, true], [petSlot, 20, 100, false], [15, 100, 100, false]] as const) {
      fighters.set(slot, { slot, name: `战位${slot}`, hp, maxHp, mp: 0, level: 0, status: 0, gone: false, player });
    }
    const result = smartChoose(defaultAi(), { me: 0, first: true, fighters, myAtk: 1, pet: null, capturePlace: false, noEscape: true,
      mem: new AiMemory(`heal-row-${petSlot}`), inv: [{ slot: 9, name: "肉", memo: "回复耐久力100" } as any] });
    assert.equal(result.kind, "item");
    assert.equal(result.target, 1, `宠物站位${petSlot}不应改变人物优先级`);
  }
});

test("手动按背包顺序逐只选技能和目标，每只只发一次，记忆隔离并跨回合保留", () => {
  storage.clear();
  const t = setup(); t.open();
  t.b.submit("guard", -1);
  assert.equal(t.commands.length, 1);
  assert.equal(t.petCommands.length, 0);
  for (let i = 0; i < 5; i++) {
    assert.equal(t.b.myPet().a.f.slot, slots[i]);
    assert.equal(t.b.myPet().info.slot, i);
    t.b.chooseSkill(i + 2, 1);
    for (const a of t.b.fighters.values()) a.rect = [0, 0, 20, 20];
    t.click(`pt-${slots[i]}-10`);
    t.b.petTarget(1);
    assert.deepEqual(t.petCommands[i], [slots[i], i + 2, 10]);
    assert.equal(t.b.petSent, i === 4);
  }
  t.b.sendPet(0, 10); t.b.submit("attack", 10);
  assert.equal(t.petCommands.length, 5); assert.equal(t.commands.length, 1);
  assert.deepEqual(t.b.mem.petSkills, { 0: 2, 1: 3, 2: 4, 3: 5, 4: 6 });
  t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [] }); t.open(200);
  t.b.submit("guard", -1);
  for (let i = 0; i < 5; i++) {
    assert.equal(t.b.petSkill, i + 2);
    assert.equal(t.b.petSelecting, true);
    t.b.sendPet(t.b.petSkill, 10);
  }
  const next = setup();
  assert.deepEqual(next.b.mem.petSkills, t.b.mem.petSkills);
});

test("旧的单宠技能记忆只迁移到原主战栏位，不重设宠物存档", () => {
  storage.clear(); storage.set("sa.battle.人物0", JSON.stringify({ lastButton: "guard", petSkill: 3 }));
  const t = setup();
  const before = JSON.stringify(t.pets);
  assert.deepEqual(t.b.mem.petSkills, { 2: 3 });
  t.open(); t.b.submit("guard", -1);
  assert.equal(t.b.petSkill, -1);
  assert.equal(JSON.stringify(t.pets), before);
});

test("无目标技能使用当前宠物的真实战斗位置", () => {
  const t = setup(); t.open(); t.b.submit("guard", -1);
  t.b.chooseSkill(1, 5);
  assert.deepEqual(t.petCommands, [[8, 1, 8]]);
  assert.equal(t.b.myPet().info.slot, 1);
});

test("手动自己、主人与排除主人的目标范围不再固定 me+5", () => {
  const t = setup(); t.open(); t.b.submit("guard", -1);
  for (const a of t.b.fighters.values()) a.rect = [0, 0, 20, 20];
  t.b.chooseSkill(1, 0);
  t.b.petTarget(0);
  assert.deepEqual(t.hits, ["pt-8-8"]);
  t.hits.length = 0; t.b.petTarget(7);
  assert.ok(!t.hits.includes("pt-8-0") && !t.hits.includes("pt-8-8"));
  t.b.chooseSkill(2, 1); t.click("pt-8-0"); t.b.petTarget(1);
  assert.deepEqual(t.petCommands, [[8, 2, 0]]);
});

test("手动群体技能按我方、敌方、全场发送范围编号，两侧slot0/10均一致", () => {
  for (const me of [0, 10]) for (const type of [2, 3, 4]) {
    const ps = me + 8, enemy = me === 0 ? 10 : 0, side = me / 10;
    for (const clicked of type === 2 ? [me, ps] : type === 3 ? [enemy] : [me, ps, enemy]) {
      const p = pet(0); p.skills = [skill(2, type)];
      const t = setup({ me, pets: [p], fighters: [fighter(me), fighter(ps, me, 0), fighter(enemy)] });
      t.open(); t.b.submit("guard", -1); t.b.chooseSkill(2, type);
      for (const a of t.b.fighters.values()) a.rect = [0, 0, 20, 20];
      t.b.petTarget(type);
      assert.deepEqual([...t.hits].sort(), (type === 2 ? [me, ps] : type === 3 ? [enemy] : [me, ps, enemy]).map((s) => `pt-${ps}-${s}`).sort());
      t.click(`pt-${ps}-${clicked}`); t.b.petTarget(type);
      assert.deepEqual(t.petCommands, [[ps, 2, type === 2 ? 20 + side : type === 3 ? 21 - side : 22]]);
    }
  }
});

test("两侧单体self、other、排除自己和主人仍按实际战斗位置发送", () => {
  for (const me of [0, 10]) for (const type of [0, 1, 6, 7]) {
    const ps = me + 8, enemy = me === 0 ? 10 : 0;
    const allowed = type === 0 ? [ps] : type === 1 ? [me, ps, enemy] : type === 6 ? [me, enemy] : [enemy];
    for (const clicked of allowed) {
      const p = pet(0); p.skills = [skill(2, type)];
      const t = setup({ me, pets: [p], fighters: [fighter(me), fighter(ps, me, 0), fighter(enemy)] });
      t.open(); t.b.submit("guard", -1); t.b.chooseSkill(2, type);
      for (const a of t.b.fighters.values()) a.rect = [0, 0, 20, 20];
      t.b.petTarget(type);
      assert.deepEqual([...t.hits].sort(), allowed.map((s) => `pt-${ps}-${s}`).sort());
      t.click(`pt-${ps}-${clicked}`); t.b.petTarget(type);
      assert.deepEqual(t.petCommands, [[ps, 2, clicked]]);
    }
  }
});

test("人物真正超时或逃跑时所有待选宠物结束，不重复发送", () => {
  for (const kind of ["none", "escape"]) {
    const t = setup(); t.open();
    if (kind === "none") t.b.menu(30101); else t.b.submit(kind, -1);
    assert.deepEqual(t.petCommands, slots.map((s) => [s, -1, -1]));
    t.b.finishPets(); assert.equal(t.petCommands.length, 5);
    assert.deepEqual(t.commands, [[kind, -1, undefined]]);
  }
});

test("人物已下令或倒地后宠物真正超时，仅结束剩余宠物", () => {
  for (const dead of [false, true]) {
    const t = setup();
    if (dead) { t.b.fighters.get(0).dead = true; t.b.fighters.get(0).hp = 0; }
    t.open(); if (!dead) t.b.submit("guard", -1);
    t.b.sendPet(0, 10);
    t.auto(true); // 超时优先于自动补齐
    t.b.petMenu(30101); t.b.petMenu(30102);
    assert.deepEqual(t.petCommands, [[8, 0, 10], ...slots.slice(1).map((s) => [s, -1, -1])]);
    assert.equal(t.commands.length, dead ? 0 : 1);
  }
});

test("主人倒地但未离场只跳过人物，活宠仍可逐只手动下令且不修改主人HP", () => {
  for (const me of [0, 10]) for (const deadFlag of [false, true]) {
    storage.clear();
    const ownSlots = slots.map((s) => s + me), enemy = me === 0 ? 10 : 0;
    const t = setup({ me, fighters: [fighter(me), ...ownSlots.map((s, i) => fighter(s, me, i)), fighter(enemy)] });
    const owner = t.b.fighters.get(me);
    owner.dead = deadFlag; owner.hp = deadFlag ? 1000 : 0;
    t.open();
    assert.equal(t.b.sent, true); assert.equal(t.b.petSent, false);
    assert.equal(t.b.playerCommand.kind, "skip");
    assert.deepEqual(t.commands, []); assert.deepEqual(t.petCommands, []);
    const deadline = t.b.deadline;
    for (let i = 0; i < 5; i++) {
      assert.ok(t.b.petMenuAt > 0);
      t.click(""); t.b.petMenu(200 + i);
      assert.equal(t.b.myPet().info.slot, i);
      t.b.chooseSkill(i + 2, 1);
      for (const a of t.b.fighters.values()) a.rect = [0, 0, 20, 20];
      t.click(`pt-${ownSlots[i]}-${enemy}`); t.b.petMenu(210 + i);
      assert.deepEqual(t.petCommands[i], [ownSlots[i], i + 2, enemy]);
      assert.equal(t.b.deadline, deadline);
      assert.equal(owner.hp, deadFlag ? 1000 : 0); assert.equal(owner.dead, deadFlag);
    }
    assert.equal(t.b.petSent, true);
    t.b.sendPet(0, enemy); t.b.submit("attack", enemy);
    assert.equal(t.petCommands.length, 5); assert.equal(t.commands.length, 0);
  }
});

test("主人倒地的手动队列中途开启自动，仅补齐未发宠物", () => {
  const t = setup(); t.b.fighters.get(0).hp = 0; t.open();
  t.b.sendPet(2, 10); t.auto(true); t.b.petMenu(200);
  assert.equal(t.commands.length, 0); assert.equal(t.petCommands.length, 5);
  assert.deepEqual(t.petCommands[0], [8, 2, 10]);
  assert.ok(t.petCommands.slice(1).every(([, sk, target]) => sk >= 0 && target === 10));
  assert.equal(t.b.petSent, true);
});

test("主人gone时手动、自动与快速均不发指令，已开宠物队列也停止", () => {
  for (const mode of ["manual", "auto", "quick"]) {
    const options = { auto: mode === "auto", quick: mode === "quick" };
    const t = setup(options); t.b.fighters.get(0).gone = true;
    if (options.quick) t.screen.quickFrame(100); else t.open();
    t.b.autoCommand(); t.b.openPetMenu(); t.b.finishPets(true);
    assert.deepEqual(t.commands, []); assert.deepEqual(t.petCommands, []);
    const pending = setup(); pending.open(); pending.b.submit("guard", -1);
    pending.b.fighters.get(0).gone = true; pending.auto(mode !== "manual");
    if (options.quick) pending.screen.quickFrame(200); else pending.b.petMenu(200);
    pending.b.sendPet(0, 10); pending.b.finishPets(true);
    assert.equal(pending.commands.length, 1); assert.deepEqual(pending.petCommands, []);
    assert.equal(pending.b.petSent, true);
  }
});

test("死亡、逃走、移除及技能资料缺失的宠物不会卡住队列", () => {
  const t = setup(); t.open();
  t.b.fighters.get(8).dead = true;
  t.b.fighters.get(5).gone = true;
  t.b.fighters.delete(9);
  t.pets.pets = t.pets.pets.filter((p) => p.slot !== 3);
  t.b.submit("guard", -1);
  assert.deepEqual(t.petCommands, [[6, -1, -1]]);
  assert.equal(t.b.myPet().info.slot, 4);
  t.b.sendPet(6, 10);
  assert.equal(t.b.petSent, true);
  const gone = setup(); gone.open(); gone.b.submit("guard", -1);
  gone.b.fighters.get(0).gone = true; gone.b.openPetMenu();
  assert.equal(gone.b.petSent, true); assert.equal(gone.petCommands.length, 0);
});

test("服务端回合到达会立即关闭未选完的宠物菜单，播放中不发旧指令", () => {
  const t = setup(); t.open(); t.b.submit("guard", -1); t.b.sendPet(0, 10);
  t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [event("guard", 0, -1)] });
  assert.equal(t.b.petMenuAt, 0); assert.equal(t.b.petSent, true);
  t.b.sendPet(0, 10); t.b.chooseSkill(0, 1);
  assert.equal(t.petCommands.length, 1);
  t.play(); t.open(200); t.b.submit("guard", -1);
  assert.equal(t.b.myPet().info.slot, 0);
});

test("单人单独收回宠物，拒绝重复派出或派出骑乘/邮件/休息宠物", () => {
  const t = setup(); t.open();
  t.b.submitPet(0); assert.equal(t.commands.length, 0);
  t.b.submitPet(-1, 6);
  assert.deepEqual(t.commands, [["pet", 6, -1]]);
  assert.deepEqual(t.petCommands, [[6, -1, -1]]);
  t.b.finishPets(); assert.equal(t.petCommands.length, 5);
  for (const state of ["ride", "mail", "rest"]) {
    const x = setup({ fighters: [fighter(0), fighter(10)], pets: [pet(0, state)] }); x.open();
    x.b.submitPet(0); assert.equal(x.commands.length, 0);
  }
  const empty = setup({ fighters: [fighter(0), fighter(10)] }); empty.open(); empty.b.submitPet(4);
  assert.deepEqual(empty.commands, [["pet", -1, 4]]);
});

test("PetIn/PetOut 按事件顺序更新归属，新召唤宠物可在同一回合行动且下一回合进入队列", () => {
  const t = setup({ fighters: [fighter(0), fighter(8, 0, 0), fighter(10)] });
  t.open(); t.b.submitPet(-1, 8);
  t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [
    event("petin", 0, 8),
    event("petout", 0, 8, { ownerSlot: 0, petSlot: 4, name: "新宠物" }),
    event("poison", 8, 8, { hp: 850, status: 1, damage: 150 }),
  ] });
  t.play();
  const a = t.b.fighters.get(8);
  assert.equal(a.f.petSlot, 4); assert.equal(a.f.ownerSlot, 0); assert.equal(a.hp, 850);
  t.open(300); t.b.submit("guard", -1);
  assert.equal(t.b.myPet().info.slot, 4);
  t.screen.onTurn({ t: "BattleTurn", turn: 2, events: [event("petout", 0, 6, { ownerSlot: 0, petSlot: 4 })] });
  t.play(); assert.equal(t.b.ownedPets(0).length, 1); assert.equal(t.b.fighters.has(6), false);
});

test("死亡、逃走和换宠事件播完后只将健康在场宠物排入下一回合", () => {
  const t = setup({ fighters: [fighter(0), fighter(8, 0, 0), fighter(5, 0, 1), fighter(9, 0, 2), fighter(10)] });
  t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [
    event("attack", 10, 8, { result: "hit", damage: 1000, hp: 0, dead: true }),
    event("leave", 5, -1), event("petin", 0, 9), event("petout", 0, 9, { ownerSlot: 0, petSlot: 4 }),
  ] }); t.play(); t.open(200); t.b.submit("guard", -1);
  assert.equal(t.b.myPet().info.slot, 4); assert.equal(t.b.petQueue.length, 1);
  t.b.sendPet(6, 10); assert.deepEqual(t.petCommands, [[9, 6, 10]]);
});

test("主人逃跑或被赶走会带走全部归属宠物，不影响队友宠物", () => {
  for (const kind of ["escape", "flee"]) {
    const t = setup({ fighters: [fighter(0), ...slots.map((s, i) => fighter(s, 0, i)), fighter(1), fighter(15, 1, 0)] });
    t.b.fighters.get(5).dead = true;
    t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [event(kind, 0, -1)] }); t.play();
    assert.ok([0, ...slots].every((s) => t.b.fighters.get(s).gone));
    assert.equal(t.b.fighters.get(15).gone, false);
    t.open(); assert.equal(t.petCommands.length, 0); assert.equal(t.commands.length, 0);
  }
});

test("普通多人/PVP布局仍仅控制归属于自己的那只，换宠保留目标位置", () => {
  const t = setup({ me: 2, solo: false, fighters: [fighter(2), fighter(7, 2, 4), fighter(0), fighter(5, 0, 0), fighter(10)] });
  t.open(); t.b.submit("guard", -1); t.b.chooseSkill(1, 5);
  assert.deepEqual(t.petCommands, [[7, 1, 7]]);
  t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [] }); t.open(200); t.b.submitPet(0, 7);
  assert.deepEqual(t.commands[1], ["pet", 7, 0]);
  const pvp = setup({ pvp: true, me: 12, fighters: [fighter(12), fighter(17, 12, 3), fighter(0), fighter(5, 0, 0)] });
  pvp.open(); pvp.b.submit("guard", -1); pvp.b.chooseSkill(1, 5);
  assert.equal(t.b.petLimit, 1);
  assert.equal(pvp.b.petLimit, 1); assert.deepEqual(pvp.petCommands, [[17, 1, 17]]);
  pvp.screen.onTurn({ t: "BattleTurn", turn: 1, events: [] }); pvp.open(200);
  pvp.click("bpet-0"); pvp.b.petChangeWindow();
  assert.deepEqual(pvp.commands[1], ["pet", 17, 0]);
  const watch = setup({ watch: true }); watch.open(); watch.b.autoCommand();
  assert.equal(watch.petCommands.length, 0); assert.equal(watch.commands.length, 0);
});

test("双人十友军的两个视角手动只控制自己的四宠，包括低位2..4", () => {
  for (const me of [0, 1]) {
    storage.clear();
    const own = duoSlots[me], t = setup({ me, petLimit: 4, fighters: duoFighters() });
    assert.deepEqual([...t.b.fighters.keys()].filter((s: number) => s < 10).sort((a: number, b: number) => a - b), Array.from({ length: 10 }, (_, i) => i));
    assert.equal(t.b.petLimit, 4);
    assert.deepEqual(t.b.ownedPets(me).map((a: any) => a.f.slot), own);
    t.open(); t.b.submit("guard", -1);
    for (let i = 0; i < own.length; i++) {
      assert.equal(t.b.myPet().a.f.slot, own[i]);
      assert.equal(t.b.myPet().info.slot, i);
      t.b.chooseSkill(i + 2, 1);
      for (const a of t.b.fighters.values()) a.rect = [0, 0, 20, 20];
      t.click(`pt-${own[i]}-10`); t.b.petTarget(1);
    }
    assert.deepEqual(t.petCommands, own.map((s, i) => [s, i + 2, 10]));
    assert.deepEqual(t.commands, [["guard", -1, undefined]]);
    assert.equal(t.b.petSent, true);
    t.b.sendPet(0, 10); t.b.finishPets();
    assert.equal(t.petCommands.length, 4);
  }
});

test("双人十友军自动及快速逐宠独立决策，不操作队友高低位宠物", () => {
  for (const me of [0, 1]) for (const quick of [false, true]) {
    const settings = defaultAi(); settings.first = settings.then = { kind: "guard", name: "", target: "auto" };
    const pets = Array.from({ length: 5 }, (_, i) => {
      const p = pet(i); p.skills = [{ ...skill(i + 2), option: "攻%+200" }]; return p;
    });
    const t = setup({ me, petLimit: 4, fighters: duoFighters(), auto: !quick, quick, settings, pets });
    for (let turn = 0; turn < 2; turn++) {
      if (turn) t.screen.onTurn({ t: "BattleTurn", turn, events: [] });
      if (quick) t.screen.quickFrame(100 + turn * 300); else { t.open(100 + turn * 100); t.b.autoCommand(); }
      assert.deepEqual(t.petCommands.slice(turn * 4), duoSlots[me].map((s, i) => [s, i + 2, 10]));
      assert.deepEqual([...t.b.aiPetKeys.keys()].sort(), [...duoSlots[me]].sort());
      assert.equal(t.commands.length, turn + 1); assert.equal(t.b.petSent, true);
      t.b.autoCommand(); t.b.finishPets(true);
      assert.equal(t.petCommands.length, (turn + 1) * 4);
    }
  }
});

test("双人满四宠拒绝第五候补，队友低位宠不能收回或替换", () => {
  for (const me of [0, 1]) {
    const t = setup({ me, petLimit: 4, fighters: duoFighters() }); t.open();
    t.b.petChangeWindow();
    assert.ok(t.texts.some((x) => x.text === "宠物4"), "第五候补仍显示在换宠列表");
    assert.ok(t.texts.every((x) => x.y < 600));
    for (const target of duoSlots[1 - me].filter((s) => s < 5)) {
      t.b.submitPet(-1, target); t.b.submitPet(4, target);
    }
    t.click("bpet-4"); t.b.petChangeWindow(); t.b.submitPet(4);
    assert.deepEqual(t.commands, []); assert.deepEqual(t.petCommands, []);
    assert.equal(t.b.sent, false); assert.equal(t.b.ownedPets(me).length, 4);
  }
});

test("双人可独立收回自己的每个低位宠，再召回原宠或派第五候补进入空位", () => {
  for (const me of [0, 1]) for (const low of duoSlots[me].filter((s) => s < 5)) for (const reserve of [false, true]) {
    storage.clear();
    const index = duoSlots[me].indexOf(low), summoned = reserve ? 4 : index;
    const t = setup({ me, petLimit: 4, fighters: duoFighters() }); t.open();
    t.click(`bpet-${index}`); t.b.petChangeWindow();
    assert.deepEqual(t.commands, [["pet", low, -1]]);
    assert.deepEqual(t.petCommands, [[low, -1, -1]]);
    t.b.finishPets();
    assert.deepEqual(t.petCommands.slice(1), duoSlots[me].filter((s) => s !== low).map((s) => [s, -1, -1]));
    t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [event("petin", me, low)] }); t.play();
    assert.equal(t.b.fighters.has(low), false);
    assert.deepEqual(t.b.ownedPets(1 - me).map((a: any) => a.f.slot), duoSlots[1 - me]);
    t.open(200); t.click(`bpet-${summoned}`); t.b.petChangeWindow();
    assert.deepEqual(t.commands[1], ["pet", -1, summoned], "多宠召唤不替换其它在场宠物");
    t.screen.onTurn({ t: "BattleTurn", turn: 2, events: [event("petout", me, low, { ownerSlot: me, petSlot: summoned })] }); t.play();
    assert.equal(t.b.ownedPets(me).length, 4);
    assert.equal(t.b.fighters.get(low).f.ownerSlot, me);
    assert.equal(t.b.fighters.get(low).f.petSlot, summoned);
    t.open(300); t.b.submit("guard", -1);
    const before = t.petCommands.length;
    while (!t.b.petSent) t.b.chooseSkill(1, 5);
    const ordered = duoSlots[me].map((s, i) => ({ slot: s, petSlot: s === low ? summoned : i })).sort((a, b) => a.petSlot - b.petSlot);
    assert.deepEqual(t.petCommands.slice(before), ordered.map(({ slot }) => [slot, 1, slot]));
  }
});

test("双人主人逃跑或被赶走只移除所属四宠，死亡低位宠随主人离场", () => {
  for (const me of [0, 1]) for (const owner of [0, 1]) for (const kind of ["escape", "flee"]) {
    const t = setup({ me, petLimit: 4, fighters: duoFighters() });
    const deadPet = t.b.fighters.get(duoSlots[owner][3]); deadPet.dead = true; deadPet.hp = 0;
    const gone = [owner, ...duoSlots[owner]];
    t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [event(kind, owner, -1)] }); t.play();
    for (const [slot, a] of t.b.fighters) assert.equal(a.gone, gone.includes(slot), `不应误移除slot${slot}`);
    t.open(200);
    if (me === owner) {
      t.b.autoCommand(); t.b.finishPets(true);
      assert.deepEqual(t.commands, []); assert.deepEqual(t.petCommands, []);
    } else {
      assert.equal(t.b.petLimit, 4, "队友离场不应将本场上限推断为单人五宠");
      t.b.submitPet(4); assert.deepEqual(t.commands, []);
      t.b.submit("guard", -1); t.b.finishPets();
      assert.deepEqual(t.petCommands, duoSlots[me].map((s) => [s, -1, -1]));
    }
  }
});

test("单人五宠上限也不会因队友中途加入而改成双人四宠", () => {
  const t = setup({ petLimit: 5, fighters: [fighter(0), ...slots.slice(0, 4).map((s, i) => fighter(s, 0, i)), fighter(10)] });
  t.screen.join({ t: "BattleJoin", fighters: [fighter(1)] }); t.play(); t.open(200);
  assert.equal(t.b.petLimit, 5);
  t.b.submitPet(4); assert.deepEqual(t.commands, [["pet", -1, 4]]);
});

test("双人十友军观战视角不能手动、自动、快速下人物或宠物指令", () => {
  for (const me of [-1, 0, 1]) for (const mode of ["manual", "auto", "quick"]) {
    const t = setup({ me, petLimit: 4, fighters: duoFighters(), watch: true, auto: mode === "auto", quick: mode === "quick" });
    for (let turn = 0; turn < 2; turn++) {
      if (turn) { t.screen.onTurn({ t: "BattleTurn", turn, events: [event("guard", 0, -1)] }); t.play(); }
      t.open(100 + turn * 300); if (mode === "quick") t.screen.quickFrame(100 + turn * 300);
      t.b.submit("guard", -1); t.b.autoCommand(); t.b.submitPet(-1, 3); t.b.submitPet(4);
      t.click("bpet-3"); t.b.petChangeWindow(); t.b.openPetMenu(); t.b.chooseSkill(1, 5); t.b.sendPet(0, 10); t.b.finishPets(true);
      assert.deepEqual(t.commands, []); assert.deepEqual(t.petCommands, []);
    }
  }
});

test("五只宠物换宠菜单均在屏幕内可点击，第五只可单独收回", () => {
  const t = setup(); t.open(); t.click("bpet-4"); t.b.petChangeWindow();
  assert.deepEqual(t.commands, [["pet", 7, -1]]);
  assert.ok(t.texts.every((x) => x.y < 600));
});

test("自动和快速战斗逐只使用技能，第一与后续计划有效，人物只发一条", () => {
  for (const quick of [false, true]) {
    const settings = defaultAi();
    settings.first = { kind: "guard", name: "", target: "auto" };
    settings.petFirst = { kind: "skill", name: "守护", target: "owner" };
    settings.petThen = { kind: "guard", name: "", target: "self" };
    const pets = Array.from({ length: 5 }, (_, i) => {
      const p = pet(i); p.skills.push({ ...skill(i + 2, 1, "PETSKILL_Guardian"), name: "守护" }); return p;
    });
    const t = setup({ auto: !quick, quick, settings, pets });
    if (quick) t.screen.quickFrame(100); else { t.open(); t.b.autoCommand(); }
    assert.equal(t.commands.length, 1); assert.equal(t.petCommands.length, 5);
    assert.deepEqual([...t.petCommands].sort((a, b) => a[0] - b[0]), slots.map((s, i) => [s, i + 2, 0]).sort((a, b) => a[0] - b[0]));
    t.b.autoCommand(); assert.equal(t.commands.length, 1); assert.equal(t.petCommands.length, 5);
    t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [] });
    if (quick) t.screen.quickFrame(400); else { t.open(200); t.b.autoCommand(); }
    assert.equal(t.commands.length, 2);
    assert.ok(t.petCommands.slice(5).every(([slot, skill, target]) => skill === 1 && target === slot));
  }
});

test("快速战斗无宠、单宠、双宠及五宠均持续推进，倒地主人也遵守40条/秒限额", () => {
  for (const count of [0, 1, 2, 5]) for (const dead of count ? [false, true] : [false]) {
    const settings = defaultAi();
    settings.first = settings.then = settings.petFirst = settings.petThen = { kind: "guard", name: "", target: "self" };
    const t = setup({ quick: true, settings, fighters: [fighter(0), ...slots.slice(0, count).map((s, i) => fighter(s, 0, i)), fighter(10)] });
    if (dead) t.b.fighters.get(0).hp = 0;
    let tokens = 40, last = 100, turn = 0, previous = 0;
    for (let now = 100; now <= 6000 && turn < 20; now += 16) {
      tokens = Math.min(40, tokens + (now - last) * 40 / 1000); last = now;
      t.screen.quickFrame(now);
      const total = t.commands.length + t.petCommands.length, sent = total - previous;
      previous = total;
      tokens -= sent;
      assert.ok(tokens >= 0, `第${turn + 1}回合触发发送过快`);
      if (sent) {
        assert.equal(sent, count + (dead ? 0 : 1));
        t.screen.onTurn({ t: "BattleTurn", turn: ++turn, events: [event("guard", 10, -1)] });
      }
    }
    assert.equal(turn, 20, "快速战斗必须持续推进，不能依赖服务端超时");
  }
});

test("快速战斗等待期间不重复发送，结束不必等待下一次发送时间", () => {
  const t = setup({ quick: true });
  t.screen.quickFrame(100);
  t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [] });
  t.screen.quickFrame(116);
  assert.equal(t.commands.length, 1); assert.equal(t.petCommands.length, 5);
  t.screen.quickFrame(350);
  assert.equal(t.commands.length, 2); assert.equal(t.petCommands.length, 10);
  let finished = false;
  t.host.finish = () => { finished = true; };
  t.screen.onEnd({ t: "BattleEnd", result: "win", exp: 0, levelUp: 0, level: 20, pets: [], items: [] });
  t.screen.quickFrame(366);
  assert.equal(finished, true);
  assert.equal(t.commands.length, 2);
});

test("主人倒地时自动和快速逐宠独立决策，连续回合不重复或发送人物指令", () => {
  for (const me of [0, 10]) for (const quick of [false, true]) for (const deadFlag of [false, true]) {
    const ownSlots = slots.map((s) => s + me), enemy = me === 0 ? 10 : 0;
    const pets = Array.from({ length: 5 }, (_, i) => {
      const p = pet(i); p.skills = [{ ...skill(i + 2), option: "攻%+200" }]; return p;
    });
    const t = setup({ me, auto: !quick, quick, pets, fighters: [fighter(me), ...ownSlots.map((s, i) => fighter(s, me, i)), fighter(enemy)] });
    const owner = t.b.fighters.get(me); owner.dead = deadFlag; owner.hp = deadFlag ? 1000 : 0;
    for (let turn = 0; turn < 2; turn++) {
      if (turn) t.screen.onTurn({ t: "BattleTurn", turn, events: [] });
      if (quick) t.screen.quickFrame(100 + turn * 300); else { t.open(100 + turn * 100); t.b.autoCommand(); t.b.petMenu(200 + turn * 100); }
      assert.deepEqual(t.petCommands.slice(turn * 5), ownSlots.map((s, i) => [s, i + 2, enemy]));
      assert.equal(t.b.petSent, true); assert.equal(t.b.aiPetKeys.size, 5);
      t.b.autoCommand(); if (quick) t.screen.quickFrame(150 + turn * 300);
      assert.equal(t.petCommands.length, (turn + 1) * 5); assert.equal(t.commands.length, 0);
      assert.equal(owner.hp, deadFlag ? 1000 : 0); assert.equal(owner.dead, deadFlag);
    }
  }
});

test("自动在人物菜单打开后发现主人倒地，skip也继续发送宠物技能", () => {
  const t = setup({ auto: true }); t.open();
  t.b.fighters.get(0).dead = true; t.b.fighters.get(0).hp = 0;
  t.b.autoCommand();
  assert.equal(t.commands.length, 0); assert.equal(t.petCommands.length, 5);
  assert.ok(t.petCommands.every(([, sk, target]) => sk >= 0 && target === 10));
  assert.equal(t.b.petSent, true);
});

test("主人复活后手动、自动与快速恢复人物正常操作，不沿用倒地skip", () => {
  for (const mode of ["manual", "auto", "quick"]) {
    const settings = defaultAi(); settings.first = settings.then = { kind: "guard", name: "", target: "auto" };
    const quick = mode === "quick", t = setup({ auto: mode === "auto", quick, settings });
    t.b.fighters.get(0).dead = true; t.b.fighters.get(0).hp = 0;
    if (quick) t.screen.quickFrame(100); else t.open();
    assert.equal(t.commands.length, 0);
    t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [event("revive", 8, 0, { hp: 1000, damage: 1000 })] });
    if (quick) t.screen.quickFrame(400);
    else {
      t.play(); t.open(200);
      assert.equal(t.b.sent, false);
      if (mode === "auto") t.b.autoCommand(); else { t.click("b-guard"); t.b.menu(300); }
    }
    assert.equal(t.b.fighters.get(0).dead, false); assert.equal(t.b.fighters.get(0).hp, 1000);
    assert.deepEqual(t.commands, [["guard", -1, undefined]]);
    assert.equal(t.b.playerCommand.kind, "guard");
    if (mode === "manual") { assert.equal(t.b.petSent, false); t.b.sendPet(2, 10); }
    else assert.equal(t.b.petSent, true);
  }
});

test("自动和快速群体技能发送规范范围编号，不受目标偏好或主人倒地影响", () => {
  for (const me of [0, 10]) for (const quick of [false, true]) for (const dead of [false, true]) {
    const ownSlots = slots.map((s) => s + me), enemy = me === 0 ? 10 : 0, side = me / 10;
    const types = [2, 3, 4, 3, 2];
    const pets = types.map((type, i) => { const p = pet(i); p.skills = [{ ...skill(i + 2, type), name: "群体" }]; return p; });
    const settings = defaultAi(); settings.first = { kind: "guard", name: "", target: "auto" };
    settings.petFirst = { kind: "skill", name: "群体", target: "self" };
    const t = setup({ me, auto: !quick, quick, settings, pets, fighters: [fighter(me), ...ownSlots.map((s, i) => fighter(s, me, i)), fighter(enemy)] });
    if (dead) t.b.fighters.get(me).hp = 0;
    if (quick) t.screen.quickFrame(100); else { t.open(); t.b.autoCommand(); }
    assert.deepEqual(t.petCommands, ownSlots.map((s, i) => [s, i + 2, types[i] === 2 ? 20 + side : types[i] === 3 ? 21 - side : 22]));
    assert.equal(t.commands.length, dead ? 0 : 1);
  }
});

test("智能自动为每只宠物选择各自的进攻技能，而不是额外四只统一普攻", () => {
  const settings = defaultAi(); settings.first = { kind: "guard", name: "", target: "auto" };
  const pets = Array.from({ length: 5 }, (_, i) => {
    const p = pet(i); p.skills = [{ ...skill(i + 2), option: "攻%+200" }]; return p;
  });
  const t = setup({ auto: true, settings, pets }); t.open(); t.b.autoCommand();
  assert.equal(t.commands.length, 1);
  for (let i = 0; i < 5; i++) assert.ok(t.petCommands.some(([s, sk, to]) => s === slots[i] && sk === i + 2 && to === 10));
});

test("手动下完人物后开启自动只补齐未发的宠物，不重复人物或已发宠物", () => {
  const t = setup(); t.open(); t.b.submit("guard", -1); t.b.sendPet(2, 10); t.auto(true); t.b.petMenu(200);
  assert.equal(t.commands.length, 1); assert.equal(t.petCommands.length, 5);
  assert.equal(t.petCommands.filter(([s]) => s === 8).length, 1);
  assert.equal(t.b.aiPetKeys.has(8), false);
});

test("新加入宠物使用自己的首次计划，已行动的宠物使用后续计划", () => {
  const settings = defaultAi(); settings.petFirst = { kind: "guard", name: "", target: "self" }; settings.petThen = { kind: "attack", name: "", target: "enemy" };
  const t = setup({ auto: true, settings, fighters: [fighter(0), fighter(8, 0, 0), fighter(10)] });
  t.open(); t.b.autoCommand();
  t.screen.onTurn({ t: "BattleTurn", turn: 1, events: [event("petout", 0, 6, { ownerSlot: 0, petSlot: 4 })] }); t.play();
  t.open(200); t.b.autoCommand();
  assert.ok(t.petCommands.some(([slot, sk, to]) => slot === 6 && sk === 1 && to === 6));
  assert.deepEqual(t.petCommands.find(([slot, sk]) => slot === 8 && sk === 0), [8, 0, 10]);
});

test("AI 使用真实宠物 self/owner 位置并保持主人的身份，支持两侧站位", () => {
  for (const me of [0, 12]) {
    const ps = me === 0 ? 9 : 16, enemy = me === 0 ? 10 : 0;
    const s = defaultAi(); s.escape = false; s.first = { kind: "guard", name: "", target: "auto" };
    const c: SmartContext = { me, first: true, fighters: new Map([me, ps, enemy].map((slot) => [slot, {
      slot, name: `人物${slot}`, hp: 1000, maxHp: 1000, mp: 100, level: 10, status: 0, gone: false, player: slot !== ps,
    } as SmartFighter])), inv: [], myAtk: 100, pet: { slot: ps, name: "宠物", atk: 100, skills: [skill(2, 1)] }, capturePlace: true, noEscape: true, mem: new AiMemory("targets") };
    for (const target of ["self", "owner", "enemy"] as const) {
      s.petFirst = { kind: "skill", name: "技能2", target };
      const cmd = smartChoose(s, c);
      assert.equal(cmd.kind, "guard");
      assert.deepEqual(cmd.pet, [2, target === "self" ? ps : target === "owner" ? me : enemy]);
    }
    c.pet!.skills = [skill(2, 5)];
    assert.deepEqual(smartChoose(s, c).pet, [2, ps]);
  }
});

test("smartChoose 主人倒地仍为宠物决策，共用skip不等于离场且不虚构主人伤害", () => {
  for (const me of [0, 10]) {
    const ps = me + 8, enemy = me === 0 ? 10 : 0;
    const s = defaultAi(); s.capture = false;
    const fighters = new Map([me, ps, enemy].map((slot) => [slot, {
      slot, name: `角色${slot}`, hp: slot === me ? 0 : slot === enemy ? 1 : 1000, maxHp: 1000, mp: 100, level: 10, status: 0, gone: false,
    }]));
    const c: SmartContext = { me, first: true, fighters, inv: [], myAtk: 1000,
      pet: { slot: ps, name: "宠物", atk: 100, skills: [skill(2)] }, capturePlace: true, noEscape: false, mem: new AiMemory("dead-owner") };
    for (const kind of [undefined, "skip", "attack"] as const) {
      c.player = kind ? { kind, target: enemy, item: -1, label: "", chat: [], pet: [-1, -1] } : undefined;
      const cmd = smartChoose(s, c);
      assert.equal(cmd.kind, "skip"); assert.equal(cmd.target, -1); assert.equal(cmd.key, "");
      assert.deepEqual(cmd.pet, [2, enemy]); assert.equal(fighters.get(me)!.hp, 0);
    }
    fighters.get(me)!.gone = true;
    assert.deepEqual(smartChoose(s, c).pet, [-1, -1]);
    fighters.get(me)!.gone = false;
    c.player = { kind: "escape", target: -1, item: -1, label: "", chat: [], pet: [-1, -1] };
    assert.deepEqual(smartChoose(s, c).pet, [-1, -1]);
    c.player = undefined; fighters.delete(enemy);
    assert.equal(smartChoose(s, c).kind, "skip");
  }
});

test("智能估值选出的群体攻击和屏障也按范围编号发送，两侧与固定计划一致", () => {
  for (const me of [0, 10]) for (const type of [2, 3, 4]) for (const func of ["PETSKILL_NormalAttack", "PETSKILL_Barrier"]) {
    if (type === 2 && func === "PETSKILL_NormalAttack") continue; // 智能进攻不攻击我方全体
    const ps = me + 8, enemy = me === 0 ? 10 : 0, side = me / 10;
    const settings = defaultAi(); settings.first = { kind: "guard", name: "", target: "auto" };
    const p = pet(0); p.skills = [skill(2, type, func)];
    const t = setup({ me, auto: true, settings, pets: [p], fighters: [fighter(me), fighter(ps, me, 0), fighter(enemy)] });
    t.b.fighters.get(ps).hp = 1;
    t.open();
    const cmd = t.b.chooseAuto();
    const expected = [2, type === 2 ? 20 + side : type === 3 ? 21 - side : 22];
    assert.deepEqual(cmd.pet, expected);
    t.b.autoCommand();
    assert.deepEqual(t.petCommands, [[ps, ...expected]]);
  }
});

test("观察学习按每个行动者映射记录，队友和 me+5 不会串到其它宠物", () => {
  const memory = new AiMemory("observe-test");
  memory.observe([
    event("attack", 0, 10, { damage: 10 }),
    event("attack", 8, 10, { damage: 80 }),
    event("attack", 9, 10, { damage: 90 }),
    event("attack", 5, 10, { damage: 999 }),
    event("attack", 10, 8, { damage: 12 }),
    event("attack", 6, 10, { result: "miss", damage: 0 }),
  ], (s) => `角色${s}`, (s) => s < 10, 0, "me:attack", new Map([[8, "pet:A:1"], [9, "pet:B:2"], [6, "pet:C:3"]]));
  assert.equal(memory.act["me:attack"][0], 10);
  assert.equal(memory.act["pet:A:1"][0], 80); assert.equal(memory.act["pet:B:2"][0], 90); assert.equal(memory.act["pet:C:3"][0], 0);
  assert.equal(memory.enemyHit["角色10"][0], 12); assert.equal(Object.keys(memory.act).length, 4);
});

test("保留服务端 400% 动画速度，移动演出仍为四倍", () => {
  const t = setup(); const a = t.b.fighters.get(8);
  const move = t.b.moveStep(a, () => [a.homeX, a.homeY], 400);
  assert.equal(move(100), false); assert.equal(move(199), false); assert.equal(move(200), true);
});

test("宠物状态循环允许第五只选为待命，并显示单人助战说明", () => {
  const t = setup(); t.pets.pets[4].state = "rest";
  const updates: [number, string][] = [];
  const w = new PetWindow({ ui: t.host.ui, pets: () => t.pets, mailPet: () => -1,
    setState: (slot: number, state: string) => updates.push([slot, state]), setMailPet: () => assert.fail("第五只不应变成邮件宠物"),
  } as any) as any;
  w.cycle(t.pets.pets[4]);
  assert.deepEqual(updates, [[4, "standby"]]);
  w.viewPage([]);
  assert.ok(t.texts.some((x) => x.text.includes("单人最多5宠 · 双人每人4宠")));
  assert.ok(t.texts.some((x) => x.text.includes("出战优先，待命补位，骑宠不算")));
});

test("出战1待命4时额外宠物不能参战，一页仍只画6行", () => {
  const t = setup({ pets: Array.from({ length: 6 }, (_, i) => pet(i, i === 2 ? "battle" : i < 5 ? "standby" : "rest")) });
  const mails: number[] = [];
  const w = new PetWindow({ ui: t.host.ui, pets: () => t.pets, mailPet: () => -1,
    setState: () => assert.fail("第 6 只不应改成待命"), setMailPet: (slot: number) => mails.push(slot),
  } as any) as any;
  w.cycle(t.pets.pets[5]);
  assert.deepEqual(mails, [5]);
  const rects: [number, number, number, number][] = [];
  w.viewPage(rects);
  assert.equal(rects[0][3] - rects[0][1], 381); // 6 行的窗口比原版 320 高
  assert.ok(t.texts.some((x) => x.text.includes("宠物5")));
});
