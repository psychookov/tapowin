const $ = s => document.querySelector(s);
let ready = false, player = null, playerLoaded = false, held = null, timer = null, busy = false;
let seq = Date.now(), muted = true, closed = false;

let toast;
function say(text, bad) {
  const m = $('#msg');
  clearTimeout(toast);
  m.textContent = text; m.hidden = false; m.classList.toggle('bad', !!bad);
  toast = setTimeout(() => { m.hidden = true; }, bad ? 9000 : 3500);
}
$('#msg').onclick = () => { $('#msg').hidden = true; };
function state(kind, text) { $('#state').className = 'state ' + kind; $('#state span').textContent = text; }

async function api(path, body) {
  const r = await fetch(path, body === undefined ? {} : {method: 'POST', headers: {'X-TapoWin': '1'}, body: JSON.stringify(body)});
  const j = await r.json();
  if (!r.ok) throw new Error(j.erro || 'falha');
  return j;
}
const ptz = (action, extra = {}) => api('/api/ptz', {action, ...extra});

async function startVideo() {
  if (!playerLoaded) {
    try { await import('/video-stream.js'); playerLoaded = true; }
    catch { say('O motor de vídeo não iniciou. Veja TapoWin-dados\\tapowin.log.', true); return; }
  }
  player?.remove(); // o componente se desconecta sozinho após alguns segundos
  player?.ondisconnect();
  player = document.createElement('video-stream');
  player.mode = 'mse';
  player.background = true;
  $('#view').prepend(player);
  player.src = new URL('/api/ws?src=' + $('#quality').value, location.href);
  player.video.muted = muted;
  player.video.controls = false;
}

// Movimento
const vector = d => {
  const s = +$('#speed').value, ix = $('#invx').checked ? -1 : 1, iy = $('#invy').checked ? -1 : 1;
  return {x: ({left: -s, right: s}[d] || 0) * ix, y: ({down: -s, up: s}[d] || 0) * iy};
};
async function sendMove() {
  if (!held || busy) return;
  busy = true;
  try { await ptz('move', {...vector(held), seq: ++seq}); }
  catch (e) { say(e.message, true); }
  busy = false;
}
function press(d) {
  if (!ready || held === d) return;
  if ($('#stepmode').checked) {
    const v = vector(d);
    ptz('step', {x: v.x * 0.3, y: v.y * 0.3, seq: ++seq}).catch(e => say(e.message, true));
    return;
  }
  release();
  held = d;
  $(`[data-d=${d}]`).classList.add('on');
  sendMove();
  timer = setInterval(sendMove, 600);
}
function stop() { ptz('stop', {seq: ++seq}).catch(e => say(e.message, true)); }
function release() {
  if (!held) return;
  $(`[data-d=${held}]`).classList.remove('on');
  held = null;
  clearInterval(timer);
  stop();
}
for (const b of document.querySelectorAll('[data-d]')) {
  b.addEventListener('pointerdown', e => { if (e.button === 0) { b.setPointerCapture(e.pointerId); press(b.dataset.d); } });
  for (const ev of ['pointerup', 'pointercancel', 'lostpointercapture', 'blur']) b.addEventListener(ev, release);
  b.addEventListener('keydown', e => { if ((e.key === ' ' || e.key === 'Enter') && !e.repeat) { e.preventDefault(); press(b.dataset.d); } });
  b.addEventListener('keyup', release);
}
const keys = {ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right'};
addEventListener('keydown', e => {
  if (!keys[e.key] || document.querySelector('dialog[open]') || e.target.matches('input,select')) return;
  e.preventDefault();
  if (!e.repeat) press(keys[e.key]);
});
addEventListener('keyup', e => { if (keys[e.key] === held) release(); });
addEventListener('blur', release);
document.addEventListener('visibilitychange', () => document.hidden && release());
$('#stop').onclick = () => { release(); stop(); };

// Posições salvas
async function loadPresets() {
  const list = await ptz('presets');
  $('#presets').replaceChildren(...list.map(p => {
    const row = document.createElement('div'); row.className = 'preset';
    const go = document.createElement('button'); go.textContent = p.name || 'Posição ' + p.token;
    const del = document.createElement('button'); del.className = 'ghost'; del.setAttribute('aria-label', 'Apagar ' + go.textContent);
    del.innerHTML = '<svg><use href="#i-x"/></svg>';
    go.onclick = () => ptz('goto', {token: p.token}).catch(e => say(e.message, true));
    del.onclick = async () => {
      if (!confirm(`Apagar "${go.textContent}"?`)) return;
      try { await ptz('remove', {token: p.token}); await loadPresets(); } catch (e) { say(e.message, true); }
    };
    row.append(go, del); return row;
  }));
}
$('#addpreset').onsubmit = async e => {
  e.preventDefault();
  const name = $('#pname').value.trim();
  if (!name) return say('Dê um nome para a posição.', true);
  try { await ptz('save', {name}); $('#pname').value = ''; await loadPresets(); say('Posição salva.'); }
  catch (err) { say(err.message, true); }
};

// Vídeo
$('#quality').onchange = () => ready && startVideo();
$('#sound').onclick = () => {
  muted = !muted;
  if (player) { player.video.muted = muted; player.video.play().catch(() => {}); }
  $('#sound span').textContent = muted ? 'Ligar som' : 'Desligar som';
  $('#soundicon').setAttribute('href', muted ? '#i-mute' : '#i-sound');
};
$('#photo').onclick = () => {
  const v = player?.video;
  if (!v?.videoWidth) return say('Ainda não há imagem para fotografar.', true);
  const c = Object.assign(document.createElement('canvas'), {width: v.videoWidth, height: v.videoHeight});
  c.getContext('2d').drawImage(v, 0, 0);
  c.toBlob(async b => {
    try {
      const r = await fetch('/api/photo', {method: 'POST', headers: {'X-TapoWin': '1'}, body: b});
      const j = await r.json();
      if (!r.ok) throw new Error(j.erro);
      say('Foto salva na pasta TapoWin-fotos.');
    } catch (e) { say('Não consegui salvar a foto: ' + e.message, true); }
  }, 'image/jpeg', 0.92);
};

// Tela cheia: na janela própria é o programa que redimensiona; no navegador, a própria página.
async function fullscreen(on) {
  const r = await api('/api/fullscreen?on=' + (on ? 1 : 0), {});
  if (r.native) {
    document.body.classList.toggle('full', r.full);
    if (r.full) { say('Pressione Esc para sair da tela cheia.'); document.activeElement?.blur(); }
  } else if (on) $('#view').requestFullscreen();
  else if (document.fullscreenElement) document.exitFullscreen();
}
const isFull = () => document.body.classList.contains('full') || !!document.fullscreenElement;
$('#full').onclick = () => fullscreen(true);
$('#view').ondblclick = () => fullscreen(!isFull());
addEventListener('keydown', e => e.key === 'Escape' && document.body.classList.contains('full') && fullscreen(false));

// Gravação
let recording = false, lastNotice = '';
function showRec(s) {
  recording = s.on;
  $('#rec').classList.toggle('on', s.on);
  const t = [s.seconds / 3600, s.seconds / 60 % 60, s.seconds % 60].map(n => String(Math.floor(n)).padStart(2, '0')).join(':');
  $('#rec span').textContent = s.on ? 'Parar' : 'Gravar';
  $('#recbadge').hidden = !s.on;
  $('#recbadge').textContent = s.writing ? 'REC ' + t : 'Aguardando vídeo';
  const size = s.usedMB >= 1024 ? (s.usedMB / 1024).toFixed(1).replace('.', ',') + ' GB' : s.usedMB + ' MB';
  $('#recinfo').textContent = `${s.on ? 'Gravando no PC.' : 'Gravação desligada.'} ${size} em disco.`;
  // Cada motivo de parada ou falha é avisado uma única vez.
  if (s.message && s.message !== lastNotice) say(s.message, true);
  lastNotice = s.message;
  for (const id of ['rquality', 'rminutes', 'rmax', 'rdelete']) $('#' + id).disabled = s.on;
  $('#locked').hidden = !s.on;
}
const pollRec = () => api('/api/record').then(showRec).catch(() => {});
$('#rec').onclick = async () => {
  $('#rec').disabled = true;
  try {
    showRec(await api('/api/record', {on: !recording, quality: $('#rquality').value, minutes: +$('#rminutes').value,
      maxGB: +$('#rmax').value, deleteOld: $('#rdelete').checked}));
  } catch (e) { say(e.message, true); }
  $('#rec').disabled = false;
};
$('#folder').onclick = () => api('/api/open', {}).catch(e => say(e.message, true));
setInterval(pollRec, 1000);
pollRec();

for (const id of ['speed', 'stepmode', 'invx', 'invy', 'quality', 'rquality', 'rminutes', 'rmax', 'rdelete']) {
  const el = $('#' + id), key = el.type === 'checkbox' ? 'checked' : 'value';
  try { const s = JSON.parse(localStorage.getItem(id)); if (s !== null) el[key] = s; } catch {}
  el.addEventListener('change', () => { try { localStorage.setItem(id, JSON.stringify(el[key])); } catch {} });
}

// Configuração
async function connect() {
  startVideo();
  state('wait', 'Conectando');
  try { await loadPresets(); state('ok', 'Controle conectado'); }
  catch (e) { state('bad', 'Sem controle'); say('Controle: ' + e.message, true); }
}
// "Ao vivo" só aparece enquanto a imagem está realmente avançando.
let lastTime = 0;
setInterval(() => {
  const t = player?.video?.currentTime || 0;
  $('#live').hidden = !(t > 0 && t !== lastTime);
  lastTime = t;
}, 1500);

// Ajustes
$('#settings').onclick = () => { release(); $('#prefs').showModal(); };
$('[data-close]').onclick = () => $('#prefs').close();
async function openSetup() {
  release();
  $('#prefs').close();
  const c = await api('/api/config'), f = $('#form').elements;
  f.host.value = c.host; f.user.value = c.user; f.pass.value = '';
  f.pass.placeholder = c.hasPass ? 'deixe vazio para manter' : '';
  f.rtspPort.value = c.rtspPort || 554; f.onvifPort.value = c.onvifPort || 2020;
  $('#ferr').textContent = '';
  $('#dlg').showModal();
}
$('#setup').onclick = openSetup;
$('#cancel').onclick = () => $('#dlg').close();
$('#form').onsubmit = async e => {
  e.preventDefault();
  const d = Object.fromEntries(new FormData(e.target));
  d.rtspPort = +d.rtspPort; d.onvifPort = +d.onvifPort;
  try { await api('/api/config', d); ready = true; $('#dlg').close(); await connect(); }
  catch (err) { $('#ferr').textContent = err.message; }
};
const alive = new EventSource('/api/alive');
alive.onerror = () => closed || say('Sem contato com o programa. Abra o TapoWin.exe novamente.', true);
$('#quit').onclick = async () => {
  if (recording && !confirm('Há uma gravação em andamento. Encerrar mesmo assim?')) return;
  closed = true; alive.close(); player?.ondisconnect();
  await api('/api/quit', {}).catch(() => {});
  window.close();
  document.body.textContent = 'TapoWin encerrado. Pode fechar esta janela.';
};

const c = await api('/api/config');
ready = c.ready;
ready ? connect() : openSetup();
