import assert from "node:assert/strict";
import { test } from "node:test";
import { PetWindow, PET_SLOTS, type PetHost } from "../src/pets.ts";
import { ItemWindow, type ItemHost } from "../src/items.ts";
import { Ui, Mouse } from "../src/ui.ts";
import type { Assets } from "../src/assets.ts";
import type { PetInfo, S2CPets } from "../src/proto.gen.ts";

Object.defineProperty(globalThis, "document", { configurable: true, value: {
  createElement: () => ({ getContext: () => ({ measureText: (text: string) => ({ width: text.length * 7 }) }) }),
} });
Object.defineProperty(globalThis, "location", { configurable: true, value: { search: "" } });

function pet(slot: number, state = "rest"): PetInfo {
  return { slot, state, name: `宠物${slot + 1}`, freeName: "", sprite: 1, level: 20, exp: 0, nextExp: 100,
    hp: 100, maxHp: 100, atk: 20, def: 20, agi: 20, loyalty: 100, attrs: [], trans: 0, maxSkill: 0, skills: [],
    canRename: true, rideable: false, items: [], guard: false, rideInfo: "no" } as PetInfo;
}

function setup(pets = Array.from({ length: PET_SLOTS }, (_, i) => pet(i))) {
  const assets = { tile: (n: number) => n, image: () => ({ page: 0, set: 0, ox: -16, oy: -8, x: 0, y: 0, w: 32, h: 16 }), page: () => null } as unknown as Assets;
  const mouse = new Mouse(), ui = new Ui(assets, mouse);
  let bag: S2CPets = { t: "Pets", battle: -1, ride: -1, pets };
  const states: [number, string][] = [], rides: number[] = [], mails: number[] = [], drops: number[] = [];
  const host = { ui, pets: () => bag, mailPet: () => -1,
    setState: (slot: number, state: string) => states.push([slot, state]), ride: (slot: number) => rides.push(slot),
    setMailPet: (slot: number) => mails.push(slot), drop: (slot: number) => drops.push(slot),
  } as unknown as PetHost;
  const window = new PetWindow(host);
  window.toggle();
  let rects: [number, number, number, number][] = [];
  const frame = () => { rects = []; ui.begin(); window.frame(rects); ui.end(); };
  const hits = () => (ui as any).hits as { id: string; x1: number; y1: number; x2: number; y2: number }[];
  const click = (id: string) => {
    frame();
    const h = hits().find((h) => h.id === id);
    assert.ok(h, `missing hit ${id}`);
    mouse.x = (h.x1 + h.x2) / 2; mouse.y = (h.y1 + h.y2) / 2; mouse.clicked = true;
    frame(); frame();
  };
  frame();
  return { ui, mouse, window, states, rides, mails, drops, frame, click, hits, rects: () => rects,
    update: (pets: PetInfo[]) => { bag = { ...bag, pets }; frame(); } };
}

test("24格宠物分4页，每页6格，边界不能继续翻页且窗口不越界", () => {
  const t = setup();
  for (let page = 0; page < 4; page++) {
    assert.ok(t.ui.texts.some((x) => x.text === `第 ${page + 1} / 4 页`));
    assert.deepEqual(t.hits().filter((h) => h.id.startsWith("pet-name")).map((h) => h.id),
      Array.from({ length: 6 }, (_, row) => `pet-name${page * 6 + row}`));
    assert.ok(t.rects().every(([x, y, x2, y2]) => x >= 0 && y >= 0 && x2 <= 800 && y2 < 540));
    if (page === 0) assert.ok(!t.hits().some((h) => h.id === "pet-page-prev"));
    if (page < 3) t.click("pet-page-next");
  }
  assert.ok(!t.hits().some((h) => h.id === "pet-page-next"));
  for (let page = 3; page > 0; page--) t.click("pet-page-prev");
  assert.ok(t.ui.texts.some((x) => x.text === "第 1 / 4 页"));
});

test("寄放后后面的宠物顶上来：按显示顺序排满，指令仍送真实格位", () => {
  const t = setup([pet(0), pet(23)]);
  assert.equal(t.ui.texts.filter((x) => x.text === "空位").length, 4);
  const name = t.hits().find((h) => h.id === "pet-name23")!;
  assert.ok(name.y1 < 290); // 第 23 格的那只在第 1 页第 2 行
  t.click("pet-name23");
  assert.ok(t.ui.texts.some((x) => x.text === "宠物24"));
  t.click("pet-prev");
  t.click("pet-return");
  assert.ok(t.ui.texts.some((x) => x.text === "第 1 / 4 页"));
  t.click("pet-st23");
  assert.deepEqual(t.states, [[23, "standby"]]);
});

test("全局待命上限4只，没有出战时下一只直接出战，不能变成第5只待命", () => {
  const t = setup([0, 6, 12, 18].map((slot) => pet(slot, "standby")).concat(pet(23)));
  t.click("pet-st23");
  assert.deepEqual(t.states, [[23, "battle"]]);
  assert.deepEqual(t.mails, []);
  t.update([0, 6, 12, 18].map((slot) => pet(slot, "standby")).concat(pet(22, "battle"), pet(23)));
  t.click("pet-st23");
  assert.deepEqual(t.states, [[23, "battle"]]);
  assert.deepEqual(t.mails, [23]);
});

test("空页没有详情按钮，最后一只被移除后详情可安全返回", () => {
  const t = setup([pet(23)]);
  for (let i = 0; i < 3; i++) t.click("pet-page-next");
  assert.ok(!t.hits().some((h) => h.id === "pet-detail"));
  for (let i = 0; i < 3; i++) t.click("pet-page-prev");
  t.click("pet-detail");
  t.update([]);
  assert.ok(t.ui.texts.some((x) => x.text.startsWith("携带 0/24")));
  assert.ok(!t.hits().some((h) => h.id === "pet-detail"));
});

test("详情页的扩展资料列出总成长：攻 + 防 + 敏，血不算", () => {
  const ext = { rank: 0, getLevel: 1, enemyId: 91, alloc: [27, 37, 22, 17], std: [27, 37, 22, 17],
    grow: [123, 145, 89, 450], real: [120, 150, 85, 460], init: [23, 25, 18, 100], resist: [0, 0, 0, 0, 0, 0],
    critical: 0, counter: 0, rare: 0, vai: 0, magic: [0, 0, 0, 0, 0, 0, 0, 0] };
  const t = setup([{ ...pet(0), ext } as PetInfo]);
  t.click("pet-detail");
  const line = t.ui.texts.find((x) => x.text.startsWith("总成长"));
  assert.ok(line, "应有总成长这一行");
  assert.equal(line.text, "总成长 预计 3.57　实际 3.55");
  t.update([{ ...pet(0), ext: { ...ext, real: [] } } as PetInfo]);
  assert.equal(t.ui.texts.find((x) => x.text.startsWith("总成长"))!.text, "总成长 预计 3.57");
});

test("最后一格的宠物骑乘发送真实格位，骑宠不能右键丢弃", () => {
  const p = { ...pet(23, "ride"), rideable: true };
  const t = setup([p]);
  t.click("pet-ride23");
  assert.deepEqual(t.rides, [23]);
  const h = t.hits().find((h) => h.id === "pet-name23")!;
  t.mouse.x = h.x1 + 4; t.mouse.y = h.y1 + 4; t.frame();
  t.mouse.rightClicked = true; t.frame();
  assert.deepEqual(t.drops, []);
});

test("治疗目标每页6宠，宠物编号1..24与队友25..29不重叠", () => {
  const t = setup();
  const uses: [number, number][] = [];
  const host = { ui: t.ui, name: () => "人物", pets: () => Array.from({ length: 24 }, (_, i) => pet(i)),
    partyMembers: () => [1, 2, 3, 4].map((slot) => ({ slot, name: `队友${slot}` })),
    use: (slot: number, target: number) => uses.push([slot, target]), petList: () => [pet(0), pet(6), pet(23)], ridePet: () => 6,
  } as unknown as ItemHost;
  const w = new ItemWindow(host) as any;
  const frame = () => { t.ui.begin(); w.selectFrame([]); t.ui.end(); };
  const click = (id: string) => {
    frame(); const h = t.hits().find((h) => h.id === id)!; assert.ok(h, id);
    t.mouse.x = (h.x1 + h.x2) / 2; t.mouse.y = (h.y1 + h.y2) / 2; t.mouse.clicked = true;
    frame(); frame();
  };
  frame();
  for (let i = 0; i < 3; i++) click("select-next");
  assert.ok(t.hits().some((h) => h.id === "select-24"));
  assert.ok(t.hits().some((h) => h.id === "select-26"));
  assert.ok(!t.hits().some((h) => h.id === "select-6"));
  assert.equal(t.ui.texts.filter((x) => x.text.startsWith("宠物")).length, 6);
  assert.ok(t.ui.texts.every((x) => x.y < 285));
  const rows = t.hits().filter((h) => /^select-\d+$/.test(h.id)).sort((a, b) => a.y1 - b.y1);
  assert.ok(rows.every((h, i) => i === 0 || h.y1 >= rows[i - 1].y2));
  assert.ok(rows.at(-1)!.y2 < t.hits().find((h) => h.id === "select-prev")!.y1);
  w.itemNo = 9; click("select-24");
  w.itemNo = 10; click("select-26");
  assert.deepEqual(uses, [[9, 24], [10, 26]]);
  w.selPet = 0; w.cyclePet(1); assert.equal(w.selPet, 23);
  w.cyclePet(1); assert.equal(w.selPet, 0);
  w.cyclePet(-1); assert.equal(w.selPet, 23);
});
