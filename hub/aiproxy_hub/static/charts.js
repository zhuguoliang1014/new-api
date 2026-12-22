export const num = (x, digits = 2) =>
  x == null
    ? "—"
    : Number(x).toLocaleString("zh-CN", {
        minimumFractionDigits: digits,
        maximumFractionDigits: digits,
      });
export const yuan = (x) => (x == null ? "—" : "¥" + num(x));
export const money = (x) => (x == null ? "—" : yuan(x / 100));
export const esc = (s) =>
  String(s ?? "").replace(
    /[&<>"']/g,
    (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c],
  );
export const total = (data, field) =>
  data.some((r) => r[field] == null) ? null : data.reduce((a, r) => a + Number(r[field]), 0);
export const icons = {
  home: "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z",
  usage: "M3 20V4m0 16h18M7 15l4-5 4 3 6-8",
  ledger: "M5 3h14v18l-3-2-4 2-4-2-3 2zM9 8h6m-6 5h4",
  check: "M21 12a9 9 0 1 1-5-8M8 11l4 4 9-10",
  calendar: "M3 5h18v16H3zM7 3v4M17 3v4M3 10h18",
  download: "M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5",
  refresh: "M3 10a9 9 0 0 1 16-4l2 3m0-6v6h-6M21 14a9 9 0 0 1-16 4l-2-3m0 6v-6h6",
  users:
    "M16 21v-2a5 5 0 0 0-5-5H7a5 5 0 0 0-5 5v2M13 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0m4-3a4 4 0 0 1 0 7m1 4q4 1 4 6",
  wallet: "M21 8H5a2 2 0 0 1 0-4h13v4M3 6v12q0 2 2 2h16V8M21 12h-5v4h5",
  plus: "M12 4v16M4 12h16",
  cost: "M20 8a9 9 0 1 0 1 6M12 3v9h9a9 9 0 0 0-9-9",
  arrow: "M5 12h14m-5-5 5 5-5 5",
};
export const icon = (name, size = 16) =>
  `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="${icons[name]}"/></svg>`;
const green = "#00886b",
  blue = "#5879dc",
  gold = "#e7a34a";
export const badge = (s, kind = "") => `<span class="badge ${kind}">${esc(s)}</span>`;
export function status(day) {
  if (day.status === "incomplete") return badge("待核对", "red");
  if (day.ongoing) return badge("今日累计", "gray");
  return badge("已核对");
}
function spark(data, id, color) {
  if (data.length < 2 || data.includes(null)) return "";
  const min = Math.min(...data),
    max = Math.max(...data),
    x = (i) => (i * 100) / (data.length - 1),
    y = (v) => 35 - ((v - min) / (max - min || 1)) * 31;
  const d = data.map((v, i) => `${i ? "L" : "M"}${x(i)},${y(v)}`).join(" ");
  return `<svg class="spark" aria-hidden="true" viewBox="0 0 100 42" preserveAspectRatio="none"><defs><linearGradient id="${id}" x1="0" x2="0" y1="0" y2="1"><stop stop-color="${color}" stop-opacity=".19"/><stop offset="1" stop-color="${color}" stop-opacity="0"/></linearGradient></defs><path d="${d} V42 H0Z" fill="url(#${id})"/><path d="${d}" fill="none" stroke="${color}" stroke-width="1.8" stroke-linejoin="round"/></svg>`;
}
export function cards(specs) {
  return `<div class="grid">${specs.map(([label, amount, hint, symbol, values = [], tag = "", unit = "¥"], i) => `<section class="card stat"><div class="stat-title">${icon(symbol, 17)}${label}${tag}</div><div class="big">${amount === null ? "—" : `<b>${unit}</b>${num(amount)}`}</div><small>${hint}</small>${spark(values, `s${i}`, ["#7de6ba", green, blue, gold][i])}</section>`).join("")}</div>`;
}
export function breakdown(days, totals) {
  const rows = [
    ["New API 余额", "wallet", green],
    ["New API 订阅", "plan", blue],
    ["Sub2 用户", "direct", gold],
  ].map(([label, key, c]) => [label, totals[key] == null ? null : Number(totals[key]), c]);
  if (days.some((r) => r.revenue == null))
    return `<section class="card pad breakdown"><h2>收益构成</h2><p class="foot">所选期间仍有待核对的用量，暂不计算占比。</p>${rows.map(([l, v]) => `<div class="source"><span>${l}</span><strong>${yuan(v)}</strong></div>`).join("")}</section>`;
  const sum = rows.reduce((a, r) => a + r[1], 0),
    percent = (v) => (sum ? (v * 100) / sum : 0);
  let offset = 0;
  const arcs = rows
    .map(([, value, c]) => {
      let span = percent(value);
      const arc = `<circle cx="80" cy="80" r="70" pathLength="100" fill="none" stroke-width="15" stroke="${c}" stroke-dasharray="${Math.max(0, span - 0.65)} 100" stroke-dashoffset="${-offset}"/>`;
      offset += span;
      return arc;
    })
    .join("");
  return `<section class="card pad breakdown"><h2>${days.some((r) => r.revenue == null) ? "已知消耗构成" : "收益构成"}</h2><div class="ring-wrap"><div class="ring"><svg viewBox="0 0 160 160" aria-hidden="true"><circle cx="80" cy="80" r="70" stroke="#eff3f3" stroke-width="15" fill="none"/>${arcs}</svg><div><small>Sub2 占比</small><strong>${num(percent(rows[2][1]), 1)}%</strong></div></div></div><div>${rows.map(([l, v, c]) => `<div class="source"><span class="label"><i class="key" style="background:${c}"></i>${l}</span><strong>${yuan(v)}</strong><small>${num(percent(v), 1)}%</small></div>`).join("")}</div></section>`;
}
const lines = [
  ["revenue", "平台收益", green],
  ["newapi", "New API", blue],
  ["direct", "Sub2 用户", gold],
];
export function panel() {
  return `<section class="card pad chart-panel"><div class="between"><h2>每日收益趋势</h2><div class="legend">${lines.map(([, l, c]) => `<span><i style="background:${c}"></i>${l}</span>`).join("")}</div></div><div class="chart" tabindex="0" role="group" aria-label="每日收益折线图，使用左右方向键查看数据，明细见下表"></div></section>`;
}
export function draw(days) {
  const root = document.querySelector(".chart");
  if (!root) return;
  const width = root.clientWidth,
    height = root.clientHeight,
    left = width < 400 ? 43 : 57,
    right = width - 17,
    top = 14,
    bottom = height - 28;
  const max = Math.max(1, ...days.map((d) => +d.known)),
    base = 10 ** Math.floor(Math.log10(max / 4)),
    step = [1, 1.25, 1.5, 2, 2.5, 3, 4, 5, 6, 7.5, 8, 10].find((v) => v * base >= max / 4) * base;
  const x = (i) =>
      days.length === 1 ? (left + right) / 2 : left + ((right - left) * i) / (days.length - 1),
    y = (v) => bottom - ((bottom - top) * v) / (step * 4);
  let svg = `<defs><linearGradient id="area" x1="0" x2="0" y1="0" y2="1"><stop stop-color="${green}" stop-opacity=".14"/><stop offset="1" stop-color="${green}" stop-opacity=".005"/></linearGradient></defs>`;
  for (let i = 0; i <= 4; i++) {
    const v = i * step,
      py = y(v);
    svg += `<path d="M${left} ${py}H${right}" stroke="#e3e9ea" stroke-dasharray="${i ? "4 4" : "0"}"/><text x="${left - 10}" y="${py + 4}" text-anchor="end">${v >= 10000 ? num(v / 1000, 1) + "k" : num(v, Number.isInteger(v) ? 0 : 2)}</text>`;
  }
  const labels = Math.min(days.length, Math.max(3, Math.floor(width / 55)));
  for (let i = 0; i < labels; i++) {
    const j = Math.round((i * (days.length - 1)) / Math.max(1, labels - 1));
    svg += `<text x="${x(j)}" y="${height - 3}" text-anchor="middle">${days[j].day.slice(5).replace("-", "/")}</text>`;
  }
  for (const [key, , color] of lines) {
    let path = "",
      dots = "",
      last = false;
    days.forEach((d, i) => {
      if (d.revenue == null) {
        last = false;
        return;
      }
      const cx = x(i),
        cy = y(d[key]);
      path += `${last ? "L" : "M"}${cx} ${cy} `;
      last = true;
      if (days.length <= 15 || i === days.length - 1)
        dots += `<circle cx="${cx}" cy="${cy}" r="${key === "revenue" ? 4 : 3}" fill="white" stroke="${color}" stroke-width="2"/>`;
    });
    if (key === "revenue" && days.every((d) => d.revenue != null))
      svg += `<path d="${path}V${bottom}H${left}Z" fill="url(#area)"/>`;
    svg += `<path d="${path}" fill="none" stroke="${color}" stroke-width="${key === "revenue" ? 2.8 : 2}" stroke-linejoin="round"/>${dots}`;
  }
  root.innerHTML = `<svg viewBox="0 0 ${width} ${height}" aria-hidden="true">${svg}<path id="guide" stroke="#80908e" stroke-dasharray="3 3"/></svg><div class="tip" role="status" hidden></div>`;
  const guide = root.querySelector("#guide"),
    tip = root.querySelector(".tip");
  let idx = days.length - 1;
  function show(i) {
    idx = Math.min(days.length - 1, Math.max(0, i));
    const d = days[idx],
      cx = x(idx);
    guide.setAttribute("d", `M${cx} ${top} V${bottom}`);
    tip.hidden = false;
    tip.style.left = `${Math.min(width - 205, Math.max(0, cx + (cx > width - 225 ? -217 : 12)))}px`;
    tip.innerHTML =
      `${d.day}　${status(d)}` +
      lines
        .map(
          ([k, l, c]) =>
            `<div class="line"><span class="label"><i class="key" style="background:${c}"></i>${l}</span><b>${yuan(d[k])}</b></div>`,
        )
        .join("");
  }
  root.onpointermove = (e) =>
    show(
      Math.round(
        ((e.clientX - root.getBoundingClientRect().left - left) / (right - left)) *
          (days.length - 1),
      ),
    );
  root.onpointerleave = root.onblur = () => {
    tip.hidden = true;
    guide.removeAttribute("d");
  };
  root.onfocus = () => show(idx);
  root.onkeydown = (e) => {
    if (["ArrowLeft", "ArrowRight"].includes(e.key)) {
      e.preventDefault();
      show(idx + (e.key === "ArrowRight" ? 1 : -1));
    }
    if (e.key === "Escape") root.onblur();
  };
}
