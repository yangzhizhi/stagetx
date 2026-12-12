import assert from "node:assert/strict";
import { test } from "node:test";
import { drawItemDropConfirm, ItemWindow, type ItemHost } from "../src/items.ts";
import { Ui, Mouse, measure } from "../src/ui.ts";
import type { Assets } from "../src/assets.ts";
import type { InvItem, S2CItemDropPagePreview } from "../src/proto.gen.ts";

Object.defineProperty(globalThis, "document", { configurable: true, value: {
  createElement: () => ({ getContext: () => ({ measureText: (text: string) => ({ width: [...text].reduce((n, c) => n + (c.charCodeAt(0) < 256 ? 7 : 14), 0) }) }) }),
} });
Object.defineProperty(globalThis, "location", { configurable: true, value: { search: "" } });

function item(slot: number, pile = 1): InvItem {
  return { slot, pile, name: `道具${slot}`, image: 1, memo: "", memo2: "", jigsaw: "", level: 1 } as InvItem;
}

function setup(items: InvItem[] = [item(9), item(24), item(53)]) {
  const assets = { tile: (n: number) => n, image: () => ({ page: 0, set: 0, ox: -16, oy: -8, x: 0, y: 0, w: 32, h: 16 }), page: () => null } as unknown as Assets;
  const mouse = new Mouse(), ui = new Ui(assets, mouse);
  const pages: number[] = [], singles: number[] = [];
  const host = { ui, level: () => 50, trans: () => 0, petList: () => [], ridePet: () => -1,
    dropPage: (page: number) => pages.push(page), drop: (slot: number) => singles.push(slot),
  } as unknown as ItemHost;
  const window = new ItemWindow(host);
  window.inv = { t: "Inventory", gold: 0, items };
  window.toggle();
  const frame = () => { ui.begin(); window.frame([]); ui.end(); };
  const hits = () => (ui as any).hits as { id: string; x1: number; y1: number; x2: number; y2: number }[];
  const click = (id: string) => {
    frame(); const h = hits().find(h => h.id === id); assert.ok(h, id);
    mouse.x = (h.x1 + h.x2) / 2; mouse.y = (h.y1 + h.y2) / 2; mouse.clicked = true;
    frame(); frame();
  };
  frame();
  return { ui, mouse, window, pages, singles, frame, click, hits };
}

test("整页按钮只请求当前页预览，不发送逐件丢弃", () => {
  const t = setup();
  for (let page = 0; page < 3; page++) {
    t.click(`inv-page${page}`); t.click("inv-drop-page");
  }
  assert.deepEqual(t.pages, [0, 1, 2]);
  assert.deepEqual(t.singles, []);
});

test("空页和只有装备时不能批量丢弃", () => {
  const t = setup([item(0), item(24)]);
  assert.ok(!t.hits().some(h => h.id === "inv-drop-page"));
  t.click("inv-page1");
  assert.ok(t.hits().some(h => h.id === "inv-drop-page"));
  t.click("inv-page2");
  assert.ok(!t.hits().some(h => h.id === "inv-drop-page"));
});

test("手持物品、加工标记和宠物装备页禁用整页按钮", () => {
  const t = setup();
  t.click("inv-9");
  assert.ok(!t.hits().some(h => h.id === "inv-drop-page"));
  (t.window as any).held = -1;
  (t.window as any).mix.set(9, 0); t.frame();
  assert.ok(!t.hits().some(h => h.id === "inv-drop-page"));
  (t.window as any).mix.clear();
  (t.window as any).setPetPage(true); t.frame();
  assert.ok(!t.hits().some(h => h.id === "inv-drop-page"));
  assert.deepEqual(t.pages, []);
});

function confirmation(items = Array.from({ length: 15 }, (_, i) => item(39 + i, i + 1))) {
  const t = setup([]);
  let preview: S2CItemDropPagePreview | null = { t: "ItemDropPagePreview", page: 2, token: "test", skipped: 2, items };
  const frame = (escape = false) => {
    t.ui.begin();
    const result = drawItemDropConfirm(t.ui, 2, preview, escape);
    t.ui.end();
    return result;
  };
  const click = (id: string) => {
    frame(); const h = t.hits().find(h => h.id === id); assert.ok(h, id);
    t.mouse.x = (h.x1 + h.x2) / 2; t.mouse.y = (h.y1 + h.y2) / 2; t.mouse.clicked = true;
    return frame();
  };
  frame();
  return { ...t, frame, click, loading: () => { preview = null; frame(); } };
}

test("15格清单、数量及确认按钮不重叠且不越界", () => {
  const t = confirmation();
  assert.ok(t.ui.texts.some(x => x.text === "丢弃背包第 3 页"));
  assert.ok(t.ui.texts.some(x => x.text.includes("15 格 / 120 件") && x.text.includes("保留特殊物品 2 格")));
  assert.equal(t.hits().filter(h => h.id.startsWith("drop-item-")).length, 15);
  assert.ok(t.ui.texts.some(x => x.text === "×15"));
  assert.ok(t.ui.texts.every(x => x.x >= 144 && x.x + measure(x.text) <= 656 && x.y >= 36 && x.y + 14 < 564));
  const rows = t.hits().filter(h => h.id.startsWith("drop-item-"));
  assert.ok(rows.every((h, i) => i === 0 || h.y1 >= rows[i - 1].y2));
  assert.ok(rows.at(-1)!.y2 < t.hits().find(h => h.id === "drop-page-confirm")!.y1);
  assert.equal(t.frame(), null);
  assert.equal(t.click("drop-page-confirm"), "confirm");
  assert.equal(t.frame(), null);
});

test("取消和 Escape 不确认，空清单和等待时不提供确认按钮", () => {
  const t = confirmation();
  assert.equal(t.click("drop-page-cancel"), "cancel");
  assert.equal(t.frame(true), "cancel");
  t.loading();
  assert.ok(!t.hits().some(h => h.id === "drop-page-confirm"));
  assert.equal(t.click("drop-page-cancel"), "cancel");
  const empty = confirmation([]);
  assert.ok(!empty.hits().some(h => h.id === "drop-page-confirm"));
  assert.ok(empty.ui.texts.some(x => x.text === "本页没有可批量丢弃的物品。"));
});

test("长物品名省略显示，悬停可核对全名与整叠数量", () => {
  const name = "非常长的自定义道具名称".repeat(5);
  const t = confirmation([{ ...item(53, 99), name }]);
  assert.ok(t.ui.texts.some(x => x.text.endsWith("…") && measure(x.text) <= 320));
  const h = t.hits().find(h => h.id === "drop-item-53")!;
  t.mouse.x = h.x1 + 1; t.mouse.y = h.y1 + 1; t.frame(); t.frame();
  assert.equal(t.ui.bottomLine, `${name} ×99`);
});
