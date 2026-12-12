import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const ws = new WebSocket('ws://127.0.0.1:8802/ws');
const queue = [], listeners = new Set();
let inventory;
ws.addEventListener('message', event => {
  const m = fillDefaults(JSON.parse(String(event.data)));
  if (m.t === 'Inventory') inventory = m;
  queue.push(m); for (const check of listeners) check();
});
const send = m => ws.send(JSON.stringify(m));
function wait(type, pred = () => true) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => { listeners.delete(check); reject(new Error(`timeout ${type}`)); }, 15000);
    const check = () => {
      const i = queue.findIndex(m => m.t === type && pred(m));
      if (i >= 0) { clearTimeout(timer); listeners.delete(check); resolve(queue.splice(i, 1)[0]); }
    };
    listeners.add(check); check();
  });
}
async function preview(page) {
  send({ t: 'ItemDropPagePreviewReq', page });
  return wait('ItemDropPagePreview', m => m.page === page);
}
async function confirm(p) {
  send({ t: 'ItemDropPage', token: p.token });
  return wait('ChatMsg', m => m.text.includes('当前页丢弃完成'));
}
async function gm(text) {
  send({ t: 'GmCommand', text });
  return wait('ChatMsg', m => m.from === 'GM');
}
try {
  await wait('Hello');
  send({ t: 'Login', account: 'duotestb', password: createHash('md5').update('DuoTestOnly42!').digest('hex') });
  assert.equal((await wait('AuthResult')).ok, true);
  await wait('ServerList'); send({ t: 'SelectLine', id: 1 }); await wait('LineSelected');
  send({ t: 'CharList' }); const list = await wait('CharListResult');
  send({ t: 'CharEnter', id: list.chars.find(c => c.name === '双宠乙').id });
  await wait('EnterFloor'); await wait('Inventory'); await wait('GmMenu');
  send({ t: 'StayEncount', on: false }); send({ t: 'AutoBattle', on: false });
  send({ t: 'Party', request: 0 });
  await gm('/warp 100 600 450');
  const before = structuredClone(inventory);
  const p0 = await preview(0), p1 = await preview(1), p2 = await preview(2);
  assert.deepEqual(p0.items.map(i => [i.slot, i.pile]), [[9, 17], [10, 2]]);
  assert.deepEqual(p1.items.map(i => i.slot), [25]); assert.equal(p1.skipped, 1);
  assert.deepEqual(p2.items.map(i => [i.slot, i.pile]), [[53, 7]]);
  assert.deepEqual(inventory, before);
  assert.match((await confirm(p2)).text, /丢弃 1 格 \/ 7 件/);
  assert.ok(!inventory.items.some(i => i.slot === 53));
  assert.deepEqual(inventory.items, before.items.filter(i => i.slot !== 53));
  send({ t: 'ItemDropPage', token: p2.token });
  await wait('ChatMsg', m => m.text.includes('无效或已过期'));
  const stale = await preview(0);
  send({ t: 'ItemMove', from: 9, to: 12 });
  await wait('Inventory', m => m.items.some(i => i.slot === 12));
  const moved = structuredClone(inventory);
  send({ t: 'ItemDropPage', token: stale.token });
  await wait('ChatMsg', m => m.text.includes('本次未丢弃任何物品'));
  assert.deepEqual(inventory, moved);
  assert.match((await confirm(await preview(0))).text, /丢弃 2 格 \/ 19 件/);
  assert.deepEqual(inventory.items.map(i => i.slot), [24, 25]);
  assert.match((await confirm(await preview(1))).text, /丢弃 1 格 \/ 3 件，保护 1 格/);
  assert.deepEqual(inventory.items.map(i => i.slot), [24]);
  await gm('/item 13088 20');
  const full = await preview(0);
  assert.equal(full.items.length, 15);
  const partial = await confirm(full);
  const match = /丢弃 (\d+) 格 \/ (\d+) 件，保护 0 格，地面不足保留 (\d+) 格/.exec(partial.text);
  assert.ok(match); assert.ok(+match[1] > 0 && +match[1] <= 4); assert.equal(+match[1] + +match[3], 15);
  const retained = structuredClone(inventory);
  assert.match((await confirm(await preview(0))).text, /丢弃 0 格 \/ 0 件/);
  assert.deepEqual(inventory, retained);
  send({ t: 'ItemDropPagePreviewReq', page: 3 });
  assert.equal((await wait('Error')).code, 'item_drop_page');
  console.log(JSON.stringify({ pages: 3, previewDoesNotMutate: true, wholeStacks: [7, 19, 3], protectedRetained: true,
    staleRejected: true, replayRejected: true, partialDrop: +match[1], retainedOnFullGround: true }));
} finally { ws.close(); }
