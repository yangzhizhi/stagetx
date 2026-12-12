// 服务端代打的端到端测试：报一次心跳后就不再报（模拟锁屏 / 关显示器），看服务端会不会自己打完。
import { createHash } from 'node:crypto';

const account = 'fivepettest';
const password = 'FivePetTest42!';
const md5 = value => createHash('md5').update(value).digest('hex');
const ws = new WebSocket('ws://127.0.0.1:8801/ws');
const messages = [];
const listeners = new Set();
let closed = false;
ws.addEventListener('message', event => {
  messages.push(JSON.parse(String(event.data)));
  for (const notify of listeners) notify();
});
ws.addEventListener('close', () => { closed = true; for (const notify of listeners) notify(); });
function wait(type, predicate = () => true, timeout = 15000) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => finish(new Error(`等 ${type} 超时；最近 ${JSON.stringify(messages.slice(-4).map(m => m.t))}`)), timeout);
    const finish = (error, result) => { clearTimeout(timer); listeners.delete(check); error ? reject(error) : resolve(result); };
    const check = () => {
      const index = messages.findIndex(m => (Array.isArray(type) ? type.includes(m.t) : m.t === type) && predicate(m));
      if (index >= 0) finish(null, messages.splice(index, 1)[0]);
      else if (closed) finish(new Error(`等 ${type} 时连接断了`));
    };
    listeners.add(check);
    check();
  });
}
const send = message => ws.send(JSON.stringify(message));
const gm = async text => { send({ t: 'GmCommand', text }); const r = await wait('ChatMsg', m => m.from === 'GM'); console.log('GM', text, '→', r.text); return r; };
const sleep = ms => new Promise(r => setTimeout(r, ms));

await wait('Hello');
send({ t: 'Login', account, password: md5(password), secret: md5('TestOnlySecret42') });
const auth = await wait('AuthResult');
if (!auth.ok) throw new Error(auth.message);
await wait('ServerList');
send({ t: 'SelectLine', id: 1 });
await wait('LineSelected');
send({ t: 'CharList' });
const list = await wait('CharListResult', m => m.chars?.length > 0);
const character = list.chars.find(c => c.name === '五宠测试员');
send({ t: 'CharEnter', id: character.id });
const enter = await wait('EnterFloor');
console.log('上线', enter.name, enter.floor);
await wait('Pets');

await gm('/warp 100 600 450');
await gm('/heal');
await gm('/where');
await gm('/look 五宠测试员');

const status0 = await wait('Status');
console.log('开始：等级', status0.level, '经验', status0.exp);

send({ t: 'ClientBeat', seq: 1 }); // 报过一次心跳，之后不再报 = 画面停了
send({ t: 'AutoBattle', on: true });
const on = await wait('AutoBattleState');
console.log('服务端代打 →', on.on);
send({ t: 'StayEncount', on: true });
const stay = await wait('StayEncountState');
console.log('原地遇敌 →', stay.on);

messages.length = 0;
const battleMsgs = [];
for (let i = 0; i < 12; i++) {
  await sleep(5000);
  for (const m of messages.splice(0)) {
    if (['BattleStart', 'BattleTurn', 'BattleEnd'].includes(m.t)) battleMsgs.push(m.t);
  }
}
console.log('画面停着的 60 秒里收到的战斗动画消息：', battleMsgs.length, battleMsgs.slice(0, 5));

send({ t: 'ClientBeat', seq: 2 }); // 画面回来了
const resync = await wait('BattleResync', undefined, 20000);
console.log('回来报账：代打', resync.battles, '场，经验 +' + resync.exp);
const status1 = await wait('Status');
console.log('结束：等级', status1.level, '经验', status1.exp, '（开始', status0.exp, '）');
ws.close();
