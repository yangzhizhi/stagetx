// 隔离验证用：让第二个测试号站到 2000(68,63) 几十秒，给浏览器里的客户端悬停核对等级用。
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fillDefaults } from '../../stoneage-web-src/client/src/proto.gen.ts';

const account = 'duotestb', character = '双宠乙';
const ws = new WebSocket('ws://127.0.0.1:8802/ws'), queue = [], listeners = new Set();
let seq = 0;
const send = (m) => ws.send(JSON.stringify(m));
const wait = (type, pred = () => true, ms = 12000) => new Promise((resolve, reject) => {
  const timer = setTimeout(() => reject(new Error(`timeout ${type}`)), ms);
  const test = () => { const i = queue.findIndex(m => m.t === type && pred(m)); if (i >= 0) { clearTimeout(timer); listeners.delete(test); resolve(queue.splice(i, 1)[0]); } };
  listeners.add(test); test();
});
ws.addEventListener('message', ev => { const m = fillDefaults(JSON.parse(String(ev.data))); m._seq = ++seq; queue.push(m); for (const t of listeners) t(); });
const beat = setInterval(() => send({ t: 'ClientBeat', seq: Date.now() }), 5000);

await wait('Hello');
send({ t: 'Login', account, password: createHash('md5').update('DuoTestOnly42!').digest('hex') });
await wait('AuthResult');
await wait('ServerList'); send({ t: 'SelectLine', id: 1 }); await wait('LineSelected');
send({ t: 'CharList' }); const list = await wait('CharListResult');
const char = list.chars.find(x => x.name === character);
send({ t: 'CharEnter', id: char.id });
await wait('EnterFloor'); await wait('Status');
send({ t: 'StayEncount', on: false }); send({ t: 'AutoBattle', on: false });
await delay(300);
send({ t: 'GmCommand', text: '/noenc' }); await delay(300);
send({ t: 'GmCommand', text: '/warp 2000 68 63' });
await wait('EnterFloor', m => m.floor === 2000);
console.log('已站好：双宠乙 @2000(68,63)，保持在线 90 秒');
await delay(90000);
clearInterval(beat); ws.close();
console.log('结束');
