const byId = id => document.getElementById(id);
const definitions = {
  cpu: {label:'CPU 使用率', unit:'%', max:100, digits:1, color:'#81b7ff'},
  rss: {label:'内存 RSS', unit:'MiB', max:512, digits:0, color:'#b3a0f3'},
  tx: {label:'上行带宽', unit:'Mb/s', max:5, digits:2, color:'#69d7ad'},
  rx: {label:'下行带宽', unit:'Mb/s', max:15, digits:2, color:'#f1c27b'}
};
const workers = [
  ['A-001',18421,71,386,2.84,8.62], ['A-002',18438,46,298,1.65,5.34],
  ['A-003',18452,39,274,1.41,4.76], ['B-001',21306,64,412,2.16,7.48],
  ['B-002',21317,51,336,1.92,6.15], ['B-003',21324,null,null,null,null]
].map(([id,pid,cpu,rss,tx,rx]) => ({id,pid,cpu,rss,tx,rx,node:id[0]}));

const end = 120;
const time = byId('time');
const metrics = Object.keys(definitions);
let start = 90;
let visible = workers;

// Deterministic sample history. A gap in B-002 illustrates interrupted collection.
function sample(worker, tick, metric) {
  const phase = workers.indexOf(worker);
  if (worker[metric] === null || (worker.id === 'B-002' && tick >= 101 && tick <= 106)) return null;
  const wave = Math.sin(tick * .42 + phase) * .12 + Math.sin(tick * 2.6 + phase) * .06;
  const peak = Math.exp(-Math.pow((tick - 103 - phase) / 2, 2)) * .35;
  const factor = metric === 'rss' ? .9 + tick / 1500 + wave * .12 : .83 + wave + peak;
  return worker[metric] * factor;
}

function clock(tick) {
  const seconds = (13 * 60 + 32) * 60 + tick * 30;
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map(part => String(part).padStart(2, '0')).join(':');
}

function trace(worker, metric) {
  const paths = [];
  let segment = [];
  for (let tick = start; tick <= end; tick++) {
    const value = sample(worker, tick, metric);
    if (value === null) {
      if (segment.length) paths.push(segment);
      segment = [];
      continue;
    }
    const x = 1000 * (tick - start) / (end - start);
    const y = 50 - 46 * value / definitions[metric].max;
    segment.push([x.toFixed(2), y.toFixed(2)]);
  }
  if (segment.length) paths.push(segment);
  if (!paths.length) return '<span class="no-data">待采样</span>';
  const shapes = paths.map(points => {
    const line = 'M' + points.map(point => point.join(',')).join(' L');
    const area = line + ' V50 H' + points[0][0] + ' Z';
    return '<path d="'+area+'" fill="var(--trace)" opacity=".10"/><path d="'+line+'" fill="none" stroke="var(--trace)" stroke-width="2" vector-effect="non-scaling-stroke"/>';
  });
  return '<svg viewBox="0 0 1000 54" preserveAspectRatio="none" aria-hidden="true">'+shapes.join('')+'</svg>';
}

function readTime() {
  const tick = Number(time.value);
  byId('rows').style.setProperty('--position', 100 * (tick-start)/(end-start) + '%');
  byId('stamp').textContent = clock(tick);
  time.setAttribute('aria-valuetext', clock(tick));
  for (const cell of byId('rows').querySelectorAll('.readout')) {
    const metric = cell.dataset.metric;
    const spec = definitions[metric];
    const value = sample(visible[Number(cell.dataset.index)], tick, metric);
    cell.textContent = value === null ? '—' : value.toFixed(spec.digits) + ' ' + spec.unit;
  }
}

function render() {
  start = end - Number(byId('window').value);
  time.min = start;
  const keyword = byId('query').value.trim().toLowerCase();
  visible = workers.filter(worker => (!byId('node').value || worker.node === byId('node').value)
    && (worker.id.toLowerCase().includes(keyword) || String(worker.pid).includes(keyword)));
  const intervals = end - start === 30 ? 3 : 4;
  const ticks = Array.from({ length: intervals + 1 }, (_, i) => {
    const label = clock(start + (end - start) * i / intervals).slice(0, 5);
    return '<span style="left:' + 100 * i / intervals + '%">' + label + '</span>';
  }).join('');
  byId('rows').innerHTML = visible.map((worker, index) => {
    const lanes = metrics.map(metric => {
      const spec = definitions[metric];
      return `<div class="grid lane" style="--trace:${spec.color};--step:${100 / intervals}%">
        <div class="metric-label">${spec.label}<small>0–${spec.max} ${spec.unit}</small></div>
        <div class="track">${trace(worker, metric)}</div>
        <span class="readout" data-index="${index}" data-metric="${metric}"></span>
      </div>`;
    }).join('');
    return `<article aria-label="进程 ${worker.id}">
      <div class="identity"><h3>${worker.id}</h3><span>节点 ${worker.node} · PID ${worker.pid}</span></div>
      <div class="grid axis"><span>指标</span><div class="ticks">${ticks}</div><span>游标读数</span></div>
      ${lanes}</article>`;
  }).join('') || '<p class="empty">没有匹配的进程</p>';
  byId('count').textContent = '显示 '+visible.length+' 个进程';
  readTime();
}

function inspect(event) {
  const track = event.target.closest('.track');
  if (!track) return;
  const bounds = track.getBoundingClientRect();
  time.value = Math.round(start + (end-start)*(event.clientX-bounds.left)/bounds.width);
  readTime();
}
byId('rows').addEventListener('pointermove', inspect);
byId('rows').addEventListener('pointerdown', inspect);
time.oninput = readTime;
byId('window').onchange = byId('node').onchange = byId('query').oninput = render;
render();
