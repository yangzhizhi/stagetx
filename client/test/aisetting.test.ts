// 战斗设定窗口的版式：新增的"服务端代打"要落在"其他"页里，文字不能压到下面的说明与"关闭"。
import assert from "node:assert/strict";
import { test } from "node:test";
import { AiWindow, type AiHost } from "../src/aisetting.ts";

Object.defineProperty(globalThis, "document", { configurable: true, value: {
  createElement: () => ({ getContext: () => ({ measureText: (s: string) => ({ width: s.length * 14 }) }) }),
} });
Object.defineProperty(globalThis, "localStorage", { configurable: true, value: {
  getItem: () => null, setItem: () => {},
} });

interface Hit { id: string; x1: number; y1: number; x2: number; y2: number }

/** 只记录热区与文字的假 Ui：点哪个标签由 want 决定 */
function fakeUi(want = "") {
  const hits: Hit[] = [], texts: { x: number; y: number; text: string }[] = [];
  const ui = {
    bottomLine: "",
    window() {}, box() {},
    text(x: number, y: number, text: string, _color: string, id?: string) {
      if (id) hits.push({ id, x1: x - 2, y1: y - 2, x2: x + text.length * 14 + 2, y2: y + 16 });
      texts.push({ x, y, text });
      return id === want;
    },
    hitBox(x1: number, y1: number, x2: number, y2: number, id: string) { hits.push({ id, x1, y1, x2, y2 }); return false; },
    hovered() { return false; },
    clicked() { return false; },
  };
  return { ui, hits, texts };
}

function host(ui: unknown): AiHost {
  return {
    ui: ui as AiHost["ui"],
    inv: () => [], petSkills: () => null,
    autoBattle: () => false, toggleAuto() {},
    quickBattle: () => false, toggleQuick() {},
    autoEncount: () => false, setAutoEncount() {},
    stayEncount: () => false, setStayEncount() {},
    autoBattleServer: () => false, setAutoBattleServer() {},
  };
}

const WINDOW = { x: 144, y: 60, x2: 656, y2: 540 };

test("其他页有服务端代打这一行，整页都在窗口里、不压到关闭", () => {
  const { ui, hits, texts } = fakeUi();
  const w = new AiWindow(host(ui));
  w.show("测试员");
  w.frame([], false);
  // 切到"其他"页
  const other = fakeUi("ai-tab-其他");
  const w2 = new AiWindow(host(other.ui));
  w2.show("测试员");
  w2.frame([], false);
  w2.frame([], false);

  const row = other.hits.find((h) => h.id === "ai-srv-row");
  assert.ok(row, "其他页应有\"服务端代打\"这一行");
  const val = other.hits.find((h) => h.id === "ai-srv-val");
  assert.ok(val, "这一行应可点");
  assert.ok(row.y1 >= WINDOW.y && row.y2 <= WINDOW.y2, `这一行应在窗口内：${JSON.stringify(row)}`);
  assert.ok(other.texts.some((t) => t.text === "服务端代打"), "应写出项目名");
  assert.ok(other.texts.some((t) => t.text.includes("服务端替人物和宠物下指令")), "应写出说明");
  // 这一页全部内容都要在"关闭"（y=504）之上
  const lowest = Math.max(...other.texts.filter((t) => t.text !== "关　闭").map((t) => t.y));
  assert.ok(lowest < 504, `其他页的内容不应压到关闭：最低 y=${lowest}`);
});

test("其他页有自动抓宠与自动丢肉", () => {
  const other = fakeUi("ai-tab-其他");
  const w = new AiWindow(host(other.ui));
  w.show("测试员");
  w.frame([], false);
  w.frame([], false);
  for (const id of ["ai-srv", "ai-cap", "ai-meat", "ai-reset"]) {
    assert.ok(other.hits.some((h) => h.id === `${id}-val`), `其他页应有 ${id}`);
  }
  assert.ok(other.texts.some((t) => t.text === "自动抓宠"), "应写出项目名");
  assert.ok(other.texts.some((t) => t.text === "自动丢肉"), "应写出项目名");
});

test("基本页照旧：自动战斗、快速战斗、自动遇敌、原地遇敌都在", () => {
  const { ui, hits, texts } = fakeUi();
  const w = new AiWindow(host(ui));
  w.show("测试员");
  w.frame([], false);
  for (const id of ["ai-auto", "ai-quick", "ai-enc", "ai-stay", "ai-heal", "ai-esc"]) {
    assert.ok(hits.some((h) => h.id === `${id}-val`), `基本页应有 ${id}`);
  }
  assert.ok(!hits.some((h) => h.id.startsWith("ai-srv")), "服务端代打不在基本页");
  assert.ok(texts.some((t) => t.text === "原地遇敌"));
});
