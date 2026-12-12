// 隔离测试用的点击桥：只放在 five-pet-test/demon-check/client，不进源码目录。
// 页面里放一个真实的 <input>，自动化用 fill 往里写 "click:<命中区 id>"，这里就在画布上派发鼠标事件；
// 同时把 WebSocket 收到的每条消息记进 window.demonEvents，方便只读核对。
(() => {
  window.demonEvents = [];
  const desc = Object.getOwnPropertyDescriptor(WebSocket.prototype, 'onmessage');
  if (desc && desc.set && !WebSocket.prototype.__demonBridge) {
    WebSocket.prototype.__demonBridge = true;
    Object.defineProperty(WebSocket.prototype, 'onmessage', {
      configurable: true,
      get() { return desc.get.call(this); },
      set(fn) {
        this.addEventListener('message', (ev) => {
          try { window.demonEvents.push(JSON.parse(String(ev.data))); } catch (e) { /* 非 JSON 不记 */ }
        });
        desc.set.call(this, fn);
      },
    });
  }

  const dispatch = (gx, gy) => {
    const c = document.getElementById('view') || document.querySelector('canvas');
    const r = c.getBoundingClientRect();
    const x = r.left + gx * (r.width / 800);
    const y = r.top + gy * (r.height / 600);
    for (const type of ['mousemove', 'mousedown', 'mouseup']) {
      c.dispatchEvent(new MouseEvent(type, { clientX: x, clientY: y, bubbles: true, button: 0 }));
    }
  };

  const run = (raw) => {
    const cmd = String(raw || '').trim();
    const xy = /^clickxy:([-\d.]+),([-\d.]+)$/.exec(cmd);
    if (xy) { dispatch(+xy[1], +xy[2]); return 'clicked-xy:' + xy[1] + ',' + xy[2]; }
    const actor = /^clickactor:(.+)$/.exec(cmd);
    if (actor) {
      const rects = (window.sa && sa.field && sa.field.actorRects) || [];
      const hit = rects.find(([a]) => a && a.name === actor[1]);
      if (!hit) return 'no-actor:' + actor[1] + ' of ' + rects.map(([a]) => a && a.name).join(',');
      const [, x1, y1, x2, y2] = hit;
      dispatch((x1 + x2) / 2, (y1 + y2) / 2);
      return 'clicked-actor:' + actor[1] + '@' + [(x1 + x2) / 2, (y1 + y2) / 2].join(',');
    }
    const m = /^click:(.+)$/.exec(cmd);
    if (!m) return 'unknown:' + cmd;
    const hits = (window.sa && sa.ui && sa.ui.hits) || [];
    const h = hits.find((x) => x.id === m[1]);
    if (!h) return 'no-hit:' + m[1] + ' of ' + hits.map((x) => x.id).join(',');
    dispatch((h.x1 + h.x2) / 2, (h.y1 + h.y2) / 2);
    return 'clicked:' + m[1];
  };

  const mount = () => {
    if (document.getElementById('demon-cmd')) return;
    const input = document.createElement('input');
    input.id = 'demon-cmd';
    input.setAttribute('aria-label', 'demon bridge command');
    input.style.cssText = 'position:fixed;left:4px;top:4px;width:260px;height:22px;z-index:99999;background:#fff;color:#000;font-size:12px';
    // fill 会连着派发 input 与 change，同一条指令会被执行两次（点击会变成双击），这里按指令 + 时间去重
    let lastCmd = '', lastAt = 0;
    const handler = () => {
      const cmd = String(input.value || '').trim(), now = performance.now();
      if (cmd === lastCmd && now - lastAt < 600) return;
      lastCmd = cmd; lastAt = now;
      input.dataset.result = run(cmd);
    };
    input.addEventListener('input', handler);
    input.addEventListener('change', handler);
    input.addEventListener('keydown', (e) => { if (e.key === 'Enter') handler(); });
    document.body.appendChild(input);
  };
  if (document.body) mount(); else document.addEventListener('DOMContentLoaded', mount);
})();
