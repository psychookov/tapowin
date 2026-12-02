const $ = s => document.querySelector(s);
const MAX = 9;
let cameras = [], selected = '', grid = true, playerLoaded = false;
let held = null, heldCam = '', timer = null, busy = false;
let seq = Date.now(), muted = true, closed = false;
const tiles = new Map(); // id -> elementos da câmera na tela
const current = () => cameras.find(c => c.id === selected);
const store = {
  get(k) { try { return JSON.parse(localStorage.getItem(k)); } catch { return null; } },
  set(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch {} },
};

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
const ptz = (action, extra = {}, cam = selected) => api('/api/ptz', {cam, action, ...extra});

// Visão: uma câmera por vez ou todas divididas.
const isGrid = () => grid && cameras.length > 1;

function stopPlayer(t) {
  if (!t.player) return;
  t.player.ondisconnect();
  t.player.remove();
  t.player = null;
  t.src = '';
  t.live.hidden = true;
}

function createTile(c) {
  const el = document.createElement('div');
  el.className = 'tile';
  el.innerHTML = '<div class="badges"><span class="badge live" hidden>Ao vivo</span><span class="badge recording" hidden></span></div><div class="tag"></div>';
  el.onclick = () => select(c.id);
  el.ondblclick = () => {
    if (cameras.length < 2) return fullscreen(!isFull());
    setView(!isGrid(), c.id);
  };
  $('#view').append(el);
  const t = {el, player: null, src: '', time: 0, live: el.querySelector('.live'), rec: el.querySelector('.recording'), tag: el.querySelector('.tag')};
  tiles.set(c.id, t);
  return t;
}

async function render(reconnect = false) {
  if (!playerLoaded && cameras.length) {
    try { await import('/video-stream.js'); playerLoaded = true; }
    catch { say('O motor de vídeo não iniciou. Veja o arquivo tapowin.log, na pasta de dados do TapoWin.', true); return; }
  }
  for (const [id, t] of tiles) {
    if (!cameras.some(c => c.id === id)) { stopPlayer(t); t.el.remove(); tiles.delete(id); }
  }
  const many = cameras.length > 1;
  $('#view').classList.toggle('grid', isGrid());
  for (const c of cameras) {
    const t = tiles.get(c.id) || createTile(c);
    const visible = isGrid() || c.id === selected;
    t.el.hidden = !visible;
    t.el.classList.toggle('selected', c.id === selected);
    t.tag.textContent = c.name;
    t.tag.hidden = !many;
    if (!visible) { stopPlayer(t); continue; } // não gasta rede com câmera escondida
    const q = $('#quality').value;
    const src = c.id + '_' + (q === 'auto' ? (isGrid() ? 'sd' : 'hd') : q);
    if (reconnect || t.src !== src) {
      stopPlayer(t);
      t.src = src;
      t.player = document.createElement('video-stream');
      t.player.mode = 'mse';
      t.player.background = true;
      t.el.prepend(t.player);
      t.player.src = new URL('/api/ws?src=' + src, location.href);
      t.player.video.controls = false;
    }
    t.player.video.muted = muted || c.id !== selected; // só a câmera escolhida tem som
  }
  $('.empty')?.remove();
  if (!cameras.length) {
    const e = document.createElement('div');
    e.className = 'empty';
    e.innerHTML = '<p>Nenhuma câmera cadastrada.</p><button class="primary">Adicionar câmera</button>';
    e.querySelector('button').onclick = () => openForm();
    $('#view').append(e);
  }
  layout();
  renderTabs();
}

// Escolhe o número de colunas que deixa as imagens 16:9 maiores no espaço disponível.
function layout() {
  if (!$('#view')) return;
  const shown = cameras.filter(c => isGrid() || c.id === selected), n = shown.length;
  if (!n) return;
  const W = $('#view').clientWidth, H = $('#view').clientHeight, gap = 8;
  let cols = 1, best = 0;
  for (let k = 1; k <= n; k++) {
    const rows = Math.ceil(n / k);
    const size = Math.min((W - gap * (k - 1)) / k / 16, (H - gap * (rows - 1)) / rows / 9);
    if (size > best) { best = size; cols = k; }
  }
  const rows = Math.ceil(n / cols), w = (W - gap * (cols - 1)) / cols, h = (H - gap * (rows - 1)) / rows;
  shown.forEach((c, i) => {
    const row = Math.floor(i / cols), inRow = Math.min(cols, n - row * cols);
    const offset = (W - inRow * w - (inRow - 1) * gap) / 2; // centraliza a última linha
    Object.assign(tiles.get(c.id).el.style, {left: offset + (i % cols) * (w + gap) + 'px', top: row * (h + gap) + 'px', width: w + 'px', height: h + 'px'});
  });
}
new ResizeObserver(layout).observe($('#view'));

function renderTabs() {
  $('#tabs').hidden = cameras.length < 2;
  const tab = (text, on, action) => {
    const b = document.createElement('button');
    b.textContent = text; b.title = text; b.setAttribute('aria-pressed', on); b.onclick = action;
    return b;
  };
  $('#tabs').replaceChildren(tab('Todas', isGrid(), () => setView(true)),
    ...cameras.map(c => tab(c.name, !isGrid() && c.id === selected, () => setView(false, c.id))));
  $('#camname').hidden = cameras.length < 2;
  $('#camname').textContent = current()?.name || '';
}

function setView(wantGrid, id = selected) {
  grid = wantGrid;
  store.set('grid', grid);
  if (id !== selected) select(id); else render();
}

let loading = 0;
function select(id) {
  if (id === selected) return;
  release(); // nunca deixa a câmera anterior em movimento
  selected = id;
  store.set('selected', id);
  render();
  connectControl();
  pollRec();
}

// Movimento
const vector = d => {
  const c = current(), s = +$('#speed').value, ix = c?.invertX ? -1 : 1, iy = c?.invertY ? -1 : 1;
  return {x: ({left: -s, right: s}[d] || 0) * ix, y: ({down: -s, up: s}[d] || 0) * iy};
};
async function sendMove() {
  if (!held || busy) return;
  busy = true;
  try { await ptz('move', {...vector(held), seq: ++seq}, heldCam); }
  catch (e) { say(e.message, true); }
  busy = false;
}
function press(d) {
  if (!current() || held === d) return;
  if ($('#stepmode').checked) {
    const v = vector(d);
    ptz('step', {x: v.x * 0.3, y: v.y * 0.3, seq: ++seq}).catch(e => say(e.message, true));
    return;
  }
  release();
  held = d;
  heldCam = selected;
  $(`[data-d=${d}]`).classList.add('on');
  sendMove();
  timer = setInterval(sendMove, 600);
}
function stop(cam = selected) { if (cam) ptz('stop', {seq: ++seq}, cam).catch(e => say(e.message, true)); }
function release() {
  if (!held) return;
  $(`[data-d=${held}]`).classList.remove('on');
  held = null;
  clearInterval(timer);
  stop(heldCam);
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

// Posições salvas (da câmera escolhida)
async function loadPresets(cam = selected) {
  const list = await ptz('presets', {}, cam);
  if (cam !== selected) return; // resposta atrasada de outra câmera
  $('#presets').replaceChildren(...list.map(p => {
    const row = document.createElement('div'); row.className = 'preset';
    const go = document.createElement('button'); go.textContent = p.name || 'Posição ' + p.token;
    const del = document.createElement('button'); del.className = 'ghost'; del.setAttribute('aria-label', 'Apagar ' + go.textContent);
    del.innerHTML = '<svg><use href="#i-x"/></svg>';
    go.onclick = () => ptz('goto', {token: p.token}, cam).catch(e => say(e.message, true));
    del.onclick = async () => {
      if (!confirm(`Apagar "${go.textContent}"?`)) return;
      try { await ptz('remove', {token: p.token}, cam); await loadPresets(cam); } catch (e) { say(e.message, true); }
    };
    row.append(go, del); return row;
  }));
}
async function connectControl() {
  const cam = selected, turn = ++loading;
  $('#presets').replaceChildren();
  if (!cam) return state('', 'Sem câmera');
  state('wait', 'Conectando');
  try { await loadPresets(cam); if (turn === loading) state('ok', 'Controle conectado'); }
  catch (e) { if (turn === loading) { state('bad', 'Sem controle'); say(`Controle de ${current()?.name}: ${e.message}`, true); } }
}
$('#addpreset').onsubmit = async e => {
  e.preventDefault();
  const name = $('#pname').value.trim(), cam = selected;
  if (!cam) return;
  if (!name) return say('Dê um nome para a posição.', true);
  try { await ptz('save', {name}, cam); $('#pname').value = ''; await loadPresets(cam); say('Posição salva.'); }
  catch (err) { say(err.message, true); }
};

// Vídeo
$('#quality').onchange = () => render();
$('#sound').onclick = () => {
  muted = !muted;
  render();
  tiles.get(selected)?.player?.video.play().catch(() => {});
  $('#sound span').textContent = muted ? 'Ligar som' : 'Desligar som';
  $('#soundicon').setAttribute('href', muted ? '#i-mute' : '#i-sound');
};
$('#photo').onclick = () => {
  const cam = selected, v = tiles.get(cam)?.player?.video;
  if (!v?.videoWidth) return say('Ainda não há imagem para fotografar.', true);
  const c = Object.assign(document.createElement('canvas'), {width: v.videoWidth, height: v.videoHeight});
  c.getContext('2d').drawImage(v, 0, 0);
  c.toBlob(async b => {
    try {
      const r = await fetch('/api/photo?cam=' + cam, {method: 'POST', headers: {'X-TapoWin': '1'}, body: b});
      const j = await r.json();
      if (!r.ok) throw new Error(j.erro);
      say('Foto salva em ' + j.file);
    } catch (e) { say('Não consegui salvar a foto: ' + e.message, true); }
  }, 'image/jpeg', 0.92);
};

// Painel lateral recolhível
function setPanel(open) {
  document.body.classList.toggle('nopanel', !open);
  const b = $('#panelbtn'), text = open ? 'Ocultar painel' : 'Mostrar painel';
  b.setAttribute('aria-expanded', open); b.setAttribute('aria-label', text); b.title = text;
  store.set('panel', open);
}
$('#panelbtn').onclick = () => { release(); setPanel(document.body.classList.contains('nopanel')); };
setPanel(store.get('panel') !== false);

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
addEventListener('keydown', e => e.key === 'Escape' && document.body.classList.contains('full') && fullscreen(false));

// Gravação
let recState = {cameras: {}, usedMB: 0};
const notices = {};
const recording = () => Object.values(recState.cameras).some(s => s.on);
const recTargets = () => $('#rall').checked ? cameras.map(c => c.id) : [selected].filter(Boolean);
const clock = n => [n / 3600, n / 60 % 60, n % 60].map(v => String(Math.floor(v)).padStart(2, '0')).join(':');

function showRec(s) {
  recState = s;
  const on = recTargets().some(id => s.cameras[id]?.on);
  $('#rec').classList.toggle('on', on);
  $('#rec span').textContent = on ? 'Parar' : 'Gravar';
  for (const c of cameras) {
    const t = tiles.get(c.id), r = s.cameras[c.id];
    if (t) {
      t.rec.hidden = !r?.on;
      t.rec.textContent = r?.writing ? 'REC ' + clock(r.seconds) : 'Aguardando vídeo';
    }
    // Cada motivo de parada ou falha é avisado uma única vez.
    const message = r?.message || '';
    if (message && message !== notices[c.id]) say(cameras.length > 1 ? `${c.name}: ${message}` : message, true);
    notices[c.id] = message;
  }
  const count = cameras.filter(c => s.cameras[c.id]?.on).length;
  const size = s.usedMB >= 1024 ? (s.usedMB / 1024).toFixed(1).replace('.', ',') + ' GB' : s.usedMB + ' MB';
  const what = !count ? 'Gravação desligada.' : cameras.length < 2 ? 'Gravando no PC.' : `Gravando ${count} de ${cameras.length} câmeras.`;
  $('#recinfo').textContent = `${what} ${size} em disco.`;
  for (const id of ['rquality', 'rminutes', 'rmax', 'rdelete']) $('#' + id).disabled = count > 0;
  $('#locked').hidden = !count;
}
const pollRec = () => api('/api/record').then(showRec).catch(() => {});
$('#rec').onclick = async () => {
  const cams = recTargets();
  if (!cams.length) return;
  const on = !cams.some(id => recState.cameras[id]?.on);
  $('#rec').disabled = true;
  try {
    showRec(await api('/api/record', {cams, on, quality: $('#rquality').value, minutes: +$('#rminutes').value,
      maxGB: +$('#rmax').value, deleteOld: $('#rdelete').checked}));
  } catch (e) { say(e.message, true); pollRec(); }
  $('#rec').disabled = false;
};
$('#rall').addEventListener('change', pollRec);
$('#folder').onclick = () => api('/api/open', {}).catch(e => say(e.message, true));
setInterval(pollRec, 1000);

for (const id of ['speed', 'stepmode', 'quality', 'rquality', 'rminutes', 'rmax', 'rdelete', 'rall']) {
  const el = $('#' + id), key = el.type === 'checkbox' ? 'checked' : 'value';
  // "vq" é a chave nova da qualidade, para que a visão dividida comece em Auto.
  const name = id === 'quality' ? 'vq' : id, saved = store.get(name);
  if (saved !== null) el[key] = saved;
  el.addEventListener('change', () => store.set(name, el[key]));
}

// "Ao vivo" só aparece enquanto a imagem está realmente avançando.
setInterval(() => {
  for (const t of tiles.values()) {
    const now = t.player?.video?.currentTime || 0;
    t.live.hidden = !(now > 0 && now !== t.time);
    t.time = now;
  }
}, 1500);

// Ajustes e cadastro de câmeras
$('#settings').onclick = () => { release(); $('#prefs').showModal(); };
$('[data-close]').onclick = () => $('#prefs').close();

async function reload(prefer, reconnect) {
  release();
  cameras = await api('/api/cameras');
  const before = selected;
  selected = [prefer, selected, store.get('selected')].find(id => cameras.some(c => c.id === id)) || cameras[0]?.id || '';
  store.set('selected', selected);
  await render(reconnect);
  if (selected !== before || reconnect) connectControl();
  pollRec();
}

function renderList() {
  $('#camlist').replaceChildren(...cameras.map(c => {
    const li = document.createElement('li'), info = document.createElement('div'), small = document.createElement('small');
    info.textContent = c.name; small.textContent = c.host; info.append(small);
    const edit = document.createElement('button'); edit.textContent = 'Editar'; edit.onclick = () => openForm(c);
    const del = document.createElement('button'); del.textContent = 'Remover'; del.className = 'danger';
    del.onclick = async () => {
      if (!confirm(`Remover "${c.name}"? As fotos e gravações são mantidas. O vídeo das outras câmeras reinicia.`)) return;
      try { await api('/api/cameras/delete', {id: c.id}); } catch (e) { say(e.message, true); }
      await reload('', true); renderList();
    };
    li.append(info, edit, del); return li;
  }));
  $('#addcam').disabled = cameras.length >= MAX;
}
function openManage() { release(); $('#prefs').close(); renderList(); $('#manage').showModal(); }
function openForm(c) {
  release();
  const form = $('#form'), f = form.elements;
  form.reset();
  f.id.value = c?.id || '';
  if (c) {
    for (const k of ['name', 'host', 'user', 'rtspPort', 'onvifPort']) f.namedItem(k).value = c[k];
    f.invertX.checked = c.invertX; f.invertY.checked = c.invertY;
  } else {
    // Versão anterior guardava a inversão no navegador.
    f.invertX.checked = !cameras.length && store.get('invx') === true;
    f.invertY.checked = !cameras.length && store.get('invy') === true;
  }
  f.pass.placeholder = c?.hasPass ? 'deixe vazio para manter' : '';
  $('#formtitle').textContent = c ? 'Editar câmera' : 'Adicionar câmera';
  $('#ferr').textContent = '';
  $('#dlg').showModal();
}
$('#setup').onclick = openManage;
$('#addcam').onclick = () => openForm();
$('#closemanage').onclick = () => $('#manage').close();
$('#cancel').onclick = () => $('#dlg').close();
$('#form').onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements, d = Object.fromEntries(new FormData(e.target));
  d.rtspPort = +d.rtspPort; d.onvifPort = +d.onvifPort;
  d.invertX = f.invertX.checked; d.invertY = f.invertY.checked;
  try {
    const r = await api('/api/cameras', d);
    $('#dlg').close();
    if (!d.id && cameras.length) { grid = true; store.set('grid', true); } // mostra a nova ao lado das outras
    const edited = d.id === selected;
    await reload(d.id ? selected : r.id, r.restarted);
    if (edited && !r.restarted) connectControl();
    if ($('#manage').open) renderList();
    if (r.warning) say(r.warning, true);
  } catch (err) { $('#ferr').textContent = err.message; }
};
const alive = new EventSource('/api/alive');
alive.onerror = () => closed || say('Sem contato com o programa. Abra o TapoWin.exe novamente.', true);
$('#quit').onclick = async () => {
  if (recording() && !confirm('Há uma gravação em andamento. Encerrar mesmo assim?')) return;
  closed = true; alive.close(); tiles.forEach(stopPlayer);
  await api('/api/quit', {}).catch(() => {});
  window.close();
  document.body.textContent = 'TapoWin encerrado. Pode fechar esta janela.';
};

grid = store.get('grid') !== false;
const notice = await api('/api/cameras?aviso');
if (notice.unreadable) alert('Não foi possível abrir o cadastro de câmeras: ele foi cifrado por outro usuário ou outro computador do Windows. Cadastre as câmeras novamente. Uma cópia do arquivo antigo foi guardada em:\n' + notice.unreadable);
await reload('', false);
if (!cameras.length) openForm();
