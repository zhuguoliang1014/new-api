import {
  esc,
  num,
  money,
  yuan,
  icon,
  badge,
  status,
  total,
  cards,
  breakdown,
  panel,
  draw,
} from "./charts.js";
const $ = (s) => document.querySelector(s),
  content = $("#content"),
  dialog = $("dialog");
const pages = { home: "经营概览", usage: "用户消耗", ledger: "财务账本", check: "数据核对" };
const modes = {
  wallet: "余额",
  plan: "订阅",
  gift: "管理员赠送",
  direct: "直接用户",
  internal: "管理员 · 排除",
  unclassified: "待核对身份",
};
const sources = { newapi: "New API", sub2: "Sub2", manual: "Hub 手工", legacy: "历史账本" };
const kinds = {
  income: "收入",
  expense: "支出",
  customer_refund: "客户退款",
  supplier_refund: "供应商退款",
  fee_refund: "手续费退回",
  historical_income: "历史净收入",
  opening: "期初余额",
  exchange: "换汇",
};
const categories = {
  upstream_credit: "上游充值",
  upstream_plan: "上游订阅",
  server: "服务器与域名",
  accounts: "采购账号",
  proxy: "代理与验证",
  promotion: "推广与赠送",
  payment_service: "支付手续费",
  other: "其他",
};
const methods = {
  alipay: "支付宝",
  alipay_offline: "支付宝线下",
  wechat: "微信",
  wechat_offline: "微信线下",
  bank: "银行转账",
  usdt: "USDT",
  other: "其他",
  historical: "历史记录",
};
const reasons = {
  reset: "订阅周期重置",
  grant: "找不到对应权益",
  receipt: "未匹配唯一付款",
  provider_amount: "缺少一致的实付凭证",
  mismatch: "总额或笔数不符",
  role_change: "历史身份待核对",
  basis: "缺少有效价格或额度",
};
const dateString = (d) => d.toISOString().slice(0, 10),
  today = () => dateString(new Date(Date.now() + 28800000)),
  shift = (d, n) => dateString(new Date(Date.parse(d) + 86400000 * n));
const timestamp = (t) =>
  t
    ? new Date(t * 1000).toLocaleString("zh-CN", {
        timeZone: "Asia/Shanghai",
        hour12: false,
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
      })
    : "未同步";
let from = shift(today(), -6),
  to = today(),
  range = "7",
  data,
  view = "home",
  page = 0,
  exportRows = [],
  renderTable,
  controller,
  toastTimer;
const dateLabel = (d) => d.replaceAll("-", ".");
const label = (v, s = "") => `<span class="${s}">${esc(v)}</span>`;
const selector = (key, all, opts) =>
  `<select id="${key}" aria-label="${all}"><option value="">${all}</option>${options(opts)}</select>`;
const options = (opts) =>
  Object.entries(opts)
    .map(([k, v]) => `<option value="${esc(k)}">${esc(v)}</option>`)
    .join("");
const byDay = () =>
  selector(
    "dayFilter",
    "全部日期",
    Object.fromEntries([...data.days].reverse().map((r) => [r.day, r.day])),
  );
const searchBox = (txt) =>
  `<input type="search" id="query" placeholder="${txt}" aria-label="${txt}">`;
const keyLink = (k, label) => `<button class="link" data-id="${esc(k)}">${label}</button>`;
const name = (r) => (r.uid ? `${r.name ? esc(r.name) + " · " : ""}#${r.uid}` : "—");
const btnDay = (day) => `<button class="link" data-day="${day}">${day}</button>`;
$("nav").innerHTML = Object.entries(pages)
  .map(([k, n]) => `<a href="#${k}">${icon(k)}${n}</a>`)
  .join("");
$("#refresh").innerHTML = icon("refresh");
$("#export").innerHTML = icon("download") + "导出";
function toast(msg) {
  clearTimeout(toastTimer);
  $("#toast").textContent = msg;
  $("#toast").hidden = false;
  toastTimer = setTimeout(() => ($("#toast").hidden = true), 3300);
}
async function api(url, body, signal) {
  const res = await fetch(url, {
    signal,
    method: body ? "POST" : "GET",
    headers: body ? { "Content-Type": "application/json", "X-Hub-Action": "ledger" } : {},
    body: body ? JSON.stringify(body) : null,
  });
  if (res.status === 401) location.replace("/");
  if (!res.ok)
    throw Error(
      {
        400: "请检查日期、金额和必填项。",
        409: "记录已变更、已关账或重复，请刷新核对。",
        403: "需要财务管理权限。",
      }[res.status] || "暂时无法读取或保存，请稍后再试。",
    );
  return res.json();
}
async function load() {
  controller?.abort();
  controller = new AbortController();
  const my = controller;
  $("#refresh").disabled = true;
  $("#export").disabled = true;
  $("#dates").innerHTML =
    icon("calendar") + dateLabel(from) + (from === to ? "" : " – " + dateLabel(to));
  document
    .querySelectorAll("[data-range]")
    .forEach((el) => el.classList.toggle("active", el.dataset.range === range));
  try {
    data = await api(`/api/report?from=${from}&to=${to}`, null, my.signal);
    if (my !== controller) return;
    render();
    $("#export").disabled = false;
  } catch (e) {
    if (e.name === "AbortError") return;
    data = null;
    $("#sync").textContent = "读取失败";
    content.innerHTML = `<div class="card empty">${esc(e.message)} <button id="retry">重试</button></div>`;
    $("#retry").onclick = load;
  } finally {
    if (my === controller) $("#refresh").disabled = false;
  }
}
function render() {
  if (!data) return;
  const active = location.hash.slice(1);
  view = Object.hasOwn(pages, active) ? active : "home";
  page = 0;
  document.title = `${pages[view]} · AiProxy Hub`;
  $("h1").textContent = pages[view];
  document.querySelectorAll("nav a").forEach((el) => {
    const selected = el.hash === "#" + view;
    el.classList.toggle("active", selected);
    if (selected) el.setAttribute("aria-current", "page");
    else el.removeAttribute("aria-current");
  });
  const latest = data.days.at(-1),
    stamp = Math.min(latest.new_at || 0, latest.sub_at || 0);
  const stale = to === today() && Date.now() / 1000 - stamp > 900;
  $("#mode").textContent = data.preview ? "本地预览" : data.operator;
  $("#avatar").innerHTML = icon("users", 18);
  $("#logout").hidden = !data.can_logout;
  $("#logout").onclick = async () => {
    try {
      await api("/api/logout", {});
      location.replace("/");
    } catch (error) {
      toast(error.message);
    }
  };
  $("#sync").innerHTML =
    `<i class="dot ${!stamp || stale ? "amber" : ""}"></i>北京时间　·　${stale ? "上次同步" : "数据快照"} ${timestamp(stamp)}　·　人民币`;
  if (view === "home") overview();
  if (view === "usage") usage();
  if (view === "ledger") ledger();
  if (view === "check") checks();
}
function table(title, head, rows, tools = "", size = 15) {
  const max = Math.max(1, Math.ceil(rows.length / size));
  page = Math.min(page, max - 1);
  const shown = rows.slice(page * size, page * size + size);
  $("#table").innerHTML =
    `<div class="table-top"><div class="inline"><h2>${title}</h2><small>共 ${num(rows.length, 0)} 条</small></div>${tools}</div><div class="table-wrap"><table><thead><tr>${head.map((h) => `<th>${h}</th>`).join("")}</tr></thead><tbody>${shown.map((row) => `<tr>${row.map((c) => `<td>${c}</td>`).join("")}</tr>`).join("")}</tbody></table>${!rows.length ? '<div class="empty">所选条件下没有记录</div>' : ""}</div>${max > 1 ? `<div class="pager"><small>第 ${page + 1} 页，共 ${max} 页</small><div class="inline"><button id="prev" ${page === 0 ? "disabled" : ""}>上一页</button><button id="next" ${page === max - 1 ? "disabled" : ""}>下一页</button></div></div>` : ""}`;
  const text = document.createElement("template");
  exportRows = [
    head,
    ...rows.map((row) =>
      row.map((c) => {
        text.innerHTML = String(c);
        return text.content.textContent;
      }),
    ),
  ];
  if (max > 1) {
    $("#prev").onclick = () => {
      page--;
      renderTable();
    };
    $("#next").onclick = () => {
      page++;
      renderTable();
    };
  }
}
function overview() {
  const days = data.days,
    sum = (k) => data.totals[k],
    vals = (k) => days.map((d) => (d[k] === null ? null : +d[k])),
    incomplete = days.filter((d) => d.revenue == null).length;
  const tag = incomplete ? badge("待核对") : "";
  content.innerHTML =
    (incomplete
      ? `<div class="alert">${incomplete} 天缺少可核实的数据，收益合计和相应折线已留空。<a href="#check">查看原因</a></div>`
      : "") +
    cards([
      [
        "平台收益",
        sum("revenue"),
        incomplete
          ? "已知部分 " + yuan(sum("known"))
          : "日均收益 " + yuan(sum("revenue") / days.length),
        "usage",
        vals("revenue"),
        tag,
      ],
      ["New API 实际消耗", sum("newapi"), "余额 + 订阅折算", "wallet", vals("newapi")],
      [
        "Sub2 用户消耗",
        days.some((d) => d.missing.includes("sub2") || d.missing.includes("mismatch"))
          ? null
          : sum("direct"),
        "已排除管理员",
        "users",
        vals("direct"),
      ],
      [
        "账本收款",
        data.cash.gross / 100,
        `${data.cash.receipts} 笔收款 · 未扣手续费`,
        "ledger",
        days.map((d) => d.cash.gross / 100),
      ],
    ]) +
    `<div class="charts">${panel()}${breakdown(days, data.totals)}</div><section class="card" id="table"></section><div class="foot">平台收益按消耗确认，收款和上游账号成本单列。点击日期查看当日用户明细。当天数据截至上次同步。</div>`;
  draw(days);
  renderTable = () =>
    table(
      "每日明细",
      [
        "日期",
        "平台收益",
        "New API 余额",
        "New API 订阅",
        "Sub2 用户",
        "账本收款",
        "上游账号成本",
        "核算状态",
      ],
      [...days]
        .reverse()
        .map((r) => [
          btnDay(r.day),
          label(yuan(r.revenue), "profit"),
          yuan(r.wallet),
          yuan(r.plan),
          yuan(r.direct),
          money(r.cash.gross),
          r.account == null ? "—" : "$" + num(r.account),
          status(r),
        ]),
      '<a class="inline profit" href="#check">核算口径 ' + icon("arrow", 14) + "</a>",
      10,
    );
  renderTable();
}
function filters() {
  document.querySelectorAll(".filters input,.filters select").forEach(
    (el) =>
      (el.oninput = () => {
        page = 0;
        renderTable();
      }),
  );
}
function usage() {
  const groups = [...new Set(data.usage.map((r) => r.group).filter(Boolean))].sort();
  content.innerHTML = `<div class="filters">${searchBox("搜索用户名或用户 ID")}${byDay()}${selector("groupBy", "计费明细", { user: "按用户汇总" })}${selector("system", "全部平台", { newapi: "New API", sub2: "Sub2" })}${selector("modeFilter", "全部方式", modes)}${selector("group", "全部分组", Object.fromEntries(groups.map((g) => [g, g])))}</div><div id="summary"></div><section class="card" id="table"></section><div class="foot">按日、用户、实际分组和订阅权益拆分。不同平台的用户 ID 独立统计。管理员消耗仅供核对。</div>`;
  renderTable = () => {
    const q = $("#query").value.trim().toLowerCase(),
      match = (id, v) => !$(id).value || $(id).value === v;
    const grouped = $("#groupBy").value === "user";
    $("#modeFilter").hidden = $("#group").hidden = grouped;
    const rows = (grouped ? data.users : data.usage)
      .filter(
        (r) =>
          match("#system", r.source) &&
          match("#dayFilter", r.day) &&
          (grouped || (match("#modeFilter", r.mode) && match("#group", r.group))) &&
          (!q || r.name.toLowerCase().includes(q) || String(r.uid) === q.replace(/^#/, "")),
      )
      .sort((a, b) => b.day.localeCompare(a.day) || b.amount - a.amount);
    const included = rows.filter((r) => !["internal", "unclassified"].includes(r.mode)),
      pending =
        rows.some((r) => r.quality === "unknown") ||
        data.days.some((r) => match("#dayFilter", r.day) && r.status === "incomplete");
    $("#summary").innerHTML =
      `<div class="section inline"><strong>${pending ? "已知消耗" : "计入收益"}　${yuan(
        total(
          included.filter((r) => r.amount != null && r.quality === "exact"),
          "amount",
        ),
      )}</strong><small>${new Set(included.map((r) => r.source + r.uid)).size} 位用户</small>${pending ? badge("待核对", "warn") : ""}</div>`;
    if (grouped) {
      table(
        "每日用户汇总",
        ["日期", "平台", "用户", "请求次数", "实际消耗（元）", "当日付款（元）", "核算"],
        rows.map((r) => [
          r.day,
          sources[r.source],
          name(r),
          num(r.requests, 0),
          num(r.amount, 6),
          money(r.paid),
          r.quality === "unknown"
            ? badge("待核对", "warn")
            : r.mode === "internal"
              ? badge("已排除", "gray")
              : badge("已核对"),
        ]),
      );
      return;
    }
    table(
      "消耗明细",
      ["日期", "平台", "用户", "分组", "扣费方式", "请求次数", "计费依据", "金额（元）", "核算"],
      rows.map((r) => {
        let formula = "实际扣费";
        if (r.mode === "wallet")
          formula = `${num(r.quota, 0)} ÷ ${num(data.days.find((d) => d.day === r.day).unit, 0)}`;
        if (r.mode === "plan")
          formula =
            `#${esc(r.sid)} · ` +
            (r.price ? `${num(r.quota, 0)} × ${esc(r.price)} ÷ ${num(r.allowance, 0)}` : "待核对");
        if (r.mode === "gift") formula = `#${esc(r.sid)} · 无付款`;

        return [
          r.day,
          sources[r.source],
          name(r),
          esc(r.group) || "—",
          modes[r.mode],
          num(r.requests, 0),
          formula,
          num(r.amount, 6),
          r.mode === "internal" && r.quality === "exact"
            ? badge("已排除", "gray")
            : r.quality === "exact"
              ? badge(r.proof === "statement" ? "凭单核实" : "已核对")
              : badge(reasons[r.reason] || "身份待核对", "warn"),
        ];
      }),
    );
  };
  filters();
  renderTable();
}
function ledger() {
  const c = data.cash,
    rows = data.entries,
    coins = Object.entries(c.coins)
      .map(([k, v]) => `${esc(k)} 收入 ${esc(v.income)}，支出 ${esc(v.expense)}`)
      .join("　·　");
  const undated = rows.filter((r) => r.day.length === 7).length;
  content.innerHTML =
    cards([
      [
        "现金净流入",
        c.balance == null ? null : c.balance / 100,
        c.balance == null ? "手续费待核实" : "净到账扣除支出与退款",
        "wallet",
      ],
      ["收款总额", c.gross / 100, `${c.receipts} 笔人民币收款`, "ledger"],
      ["净到账", c.net == null ? null : c.net / 100, `已核实手续费 ${money(c.fees)}`, "usage"],
      ["经营支出", c.expenses / 100, `净退款 ${money(c.refunds)}`, "cost"],
    ]) +
    `<div class="foot">${coins ? `<span>${coins}，原币单列</span>` : ""}<span>${c.pendingFees} 笔手续费待确认，${c.unresolved} 笔未确定净额</span></div>` +
    (undated
      ? `<div class="alert">另有 ${undated} 条仅按月记录的旧账，净收 ${money(data.monthly.net)}，支出 ${money(data.monthly.expenses)}。未分配到具体日期。</div>`
      : "") +
    `<div class="filters">${searchBox("搜索订单号、用户 ID、付款人或备注")}${selector("kind", "全部类型", kinds)}${selector("source", "全部来源", sources)}${selector("state", "全部状态", { open: "待核实", done: "已记录", void: "已作废" })}<button class="primary" id="add">${icon("plus")}新增账目</button></div><section id="table" class="card"></section>`;
  $("#add").onclick = addEntry;
  renderTable = () => {
    const q = $("#query").value.trim().toLowerCase(),
      kind = $("#kind").value,
      source = $("#source").value,
      state = $("#state").value;
    const status = (r) =>
      r.voided
        ? "void"
        : r.review || (r.kind === "income" && r.currency === "CNY" && !r.fee_confirmed)
          ? "open"
          : "done";
    const filtered = rows.filter(
      (r) =>
        (!kind || r.kind === kind) &&
        (!source || r.source === source) &&
        (!state || status(r) === state) &&
        (!q ||
          [r.ref, r.payer, r.note, r.counterparty, r.uid ? "#" + r.uid : "", r.category]
            .join(" ")
            .toLowerCase()
            .includes(q)),
    );
    table(
      "收支流水",
      [
        "账务日期",
        "类型",
        "来源",
        "用户",
        "方式 / 付款人",
        "分类 / 订单 / 备注",
        "金额",
        "手续费",
        "状态",
        "操作",
      ],
      filtered.map((r) => {
        const text =
          r.ref ||
          [categories[r.category] || data.categories[r.category], r.counterparty, r.note]
            .filter(Boolean)
            .join(" · ");
        return [
          r.day,
          esc(kinds[r.kind] || r.kind),
          sources[r.source],
          name(r),
          esc([methods[r.method] || r.method, r.payer].filter(Boolean).join(" / ")),
          `<div class="note" title="${esc(text)}">${esc(text)}</div>`,
          r.currency === "CNY"
            ? money(r.amount_cents)
            : esc((r.wallet_amount || num(r.amount_cents / 100)) + " " + r.currency),
          r.kind === "income" && r.currency === "CNY"
            ? r.fee_confirmed
              ? money(r.fee_cents)
              : "待确认"
            : "—",
          status(r) === "void"
            ? badge("已作废", "gray")
            : status(r) === "open"
              ? badge(r.review ? "待复核" : "待核费", "warn")
              : badge("已记录"),
          keyLink(r.key, "详情"),
        ];
      }),
    );
  };
  filters();
  renderTable();
}
function checks() {
  const orders = data.orders,
    d = data.days,
    last = d.at(-1),
    missing = {
      partial: "未取到日终快照",
      role_change: "历史身份待核对",
      newapi: "缺 New API",
      sub2: "缺 Sub2",
      mismatch: "请求数或金额不一致",
    };
  content.innerHTML = `<section class="card detail section"><div class="between"><h2>订单核对</h2>${orders?.unavailable?.length ? badge("同步不完整", "warn") : orders ? badge(orders.review ? `${orders.review} 笔待复核` : "已完成", orders.review ? "warn" : "") : badge("暂无记录", "gray")}</div><p>${orders ? `${timestamp(orders.at)} 核对收款订单，匹配 ${orders.matched} 笔，补录 ${orders.added} 笔，待复核 ${orders.review} 笔。` : "尚未运行订单核对。"} 付款和消耗分别记录，余额购买订阅、零金额订单和重复镜像不重复入账。</p></section><section class="card detail section"><h2>收益核算口径</h2><p>每日收益 = New API 实际消耗 + Sub2 非管理员实际扣费。两端以北京时间零点为日界。该数值未扣除上游成本、手续费和经营支出。</p><p>余额按已结算额度 ÷ 单位额度换算。订阅用已结算额度 × 购买实付 ÷ 订阅总额度，订单必须与权益唯一对应，额度必须与购买快照一致。管理员赠送单列为零收入。凭证不全、额度冲突或周期重置时保留空值。</p><p>Sub2 的 actual_cost 按 1 单位 = 1 元统计。按同步时的账号角色排除管理员。所选末日排除的管理员 ID 为 ${last.admins.map((id) => "#" + id).join("、") || "待同步"}。上游账号成本按 Sub2 的 total_account_cost 原单位单列，包含管理员链路。当天用户扣费与上游成本分别读取，用户扣费快照最多缓存 5 分钟。${last.ongoing && last.sub_requests != null && last.account_requests != null ? `当天扣费快照含 ${last.sub_requests} 笔请求，成本快照含 ${last.account_requests} 笔。` : ""}</p></section><section id="table" class="card"></section>`;
  if (orders?.issues?.length || orders?.unavailable?.length) {
    const warning = [
      ...(orders.unavailable || []).map((s) => `${esc(sources[s])} 订单查询失败`),
      ...(orders.issues || []).map((r) =>
        r.day
          ? `<button class="link" data-order="${esc(r.order)}" data-when="${esc(r.day)}">${esc(sources[r.source])} · ${esc(r.day)} · 查看原单</button>`
          : `${esc(sources[r.source])} · ${esc(r.order)}`,
      ),
    ];
    content.insertAdjacentHTML(
      "afterbegin",
      `<div class="alert">待核对　${warning.join("，")}</div>`,
    );
  }
  renderTable = () =>
    table(
      "逐日核对",
      [
        "日期",
        "New API 快照",
        "Sub2 快照",
        "Sub2 总扣费",
        "排除管理员",
        "计入 Sub2",
        "赠送请求",
        "待核实请求",
        "核对结果",
      ],
      [...d]
        .reverse()
        .map((r) => [
          btnDay(r.day),
          timestamp(r.new_at),
          timestamp(r.sub_at),
          num(r.sub_actual, 4),
          num(r.internal, 4),
          num(r.direct, 4),
          num(r.gift_requests, 0),
          num(r.unknown, 0),
          r.missing.length ? badge(r.missing.map((k) => missing[k]).join("、"), "warn") : status(r),
        ]),
    );
  renderTable();
}
function modal(title, fields, onSubmit, action = "保存") {
  $("#modalTitle").textContent = title;
  $("#fields").innerHTML = fields;
  $("#submit").textContent = action;
  $("#error").textContent = "";
  $("#submit").hidden = !onSubmit;
  $("#cancel").textContent = onSubmit ? "取消" : "关闭";
  $("#modal").onsubmit = async (e) => {
    e.preventDefault();
    if (!onSubmit || $("#submit").disabled) return;
    const fields = Object.fromEntries(new FormData(e.currentTarget));
    $("#submit").disabled = true;
    try {
      await onSubmit(fields);
      dialog.close();
    } catch (e) {
      $("#error").textContent = e.message;
    } finally {
      $("#submit").disabled = false;
    }
  };
  if (!dialog.open) dialog.showModal();
}
$("#close").onclick = $("#cancel").onclick = () => dialog.close();
const dateInput = (text, key, day) =>
  `<label>${text}<input name="${key}" type="date" value="${day}" required max="${today()}"></label>`;
const feeInput = (fee) =>
  `<label id="feeLabel">手续费（元）<input name="fee" inputmode="decimal" value="${fee}" required pattern="[0-9]+([.][0-9]{1,2})?"></label>`;
const field = (txt, key, opts) =>
  `<label>${txt}<select name="${key}">${options(opts)}</select></label>`;
const reason = `<label class="wide">变更原因<input name="reason" required maxlength="250"></label>`;
function addEntry() {
  const id = crypto.randomUUID();
  modal(
    "新增账目",
    field("收支类型", "kind", {
      expense: "支出",
      income: "收入",
      customer_refund: "客户退款",
      supplier_refund: "供应商退款",
      fee_refund: "手续费退回",
    }) +
      dateInput("账务日期", "day", to) +
      field("币种", "currency", { CNY: "人民币", USDT: "USDT", USDC: "USDC" }) +
      field("关联原账目（所选日期范围）", "related_key", {}) +
      `<label>金额<input name="amount" required pattern="[0-9]+([.][0-9]{1,2})?" inputmode="decimal" placeholder="0.00"></label>` +
      field("付款方式", "method", {
        alipay: "支付宝",
        wechat: "微信",
        bank: "银行转账",
        other: "其他",
      }) +
      field("支出分类", "category", { ...data.categories, ...categories }) +
      field("付款人", "payer", { "": "请选择", 国良: "国良", 西强: "西强" }) +
      feeInput("") +
      `<label class="wide">交易对方<input name="counterparty" maxlength="100"></label><label class="wide">摘要<textarea rows="2" required name="note" maxlength="250"></textarea></label>`,
    async (values) => {
      await api("/api/entries", { ...values, id });
      toast("已记入 Hub 账本");
      await load();
    },
    "确认记账",
  );
  const kind = $("[name=kind]"),
    payer = $("[name=payer]"),
    category = $("[name=category]");
  const currency = $("[name=currency]"),
    related = $("[name=related_key]"),
    amount = $("[name=amount]");
  currency.onchange = kind.onchange = () => {
    const exp = kind.value === "expense";
    payer.required = exp;
    payer.disabled = category.disabled = !exp;
    category.parentElement.hidden = payer.parentElement.hidden = !exp;
    const refund = kind.value.endsWith("_refund");
    if (refund) currency.value = "CNY";
    currency.disabled = refund;
    related.parentElement.hidden = related.disabled = !refund;
    related.required = refund;
    if (refund)
      related.innerHTML = options({
        "": "请选择原账目",
        ...Object.fromEntries(
          data.entries
            .filter(
              (r) =>
                !r.voided &&
                r.currency === "CNY" &&
                (kind.value === "supplier_refund"
                  ? r.kind === "expense"
                  : ["income", "historical_income"].includes(r.kind)) &&
                (kind.value !== "fee_refund" || r.fee_confirmed),
            )
            .map((r) => [
              r.key,
              `${r.day} · ${money(r.amount_cents)} · ${r.ref || r.note || r.key}`,
            ]),
        ),
      });
    amount.pattern =
      currency.value === "CNY" ? "[0-9]+([.][0-9]{1,2})?" : "[0-9]+([.][0-9]{1,18})?";
    $("#feeLabel").hidden = $("[name=fee]").disabled =
      kind.value !== "income" || currency.value !== "CNY";
  };
  kind.onchange();
}
async function detail(key) {
  const row = data.entries.find((r) => r.key === key);
  if (!row) return;
  const { changes } = await api(`/api/entries/${encodeURIComponent(key)}/history`);
  const canChange = !row.voided && !data.locked.includes(row.day.slice(0, 7)),
    canVoid = canChange && row.source === "manual",
    canCheck = canChange && row.kind === "income" && row.currency === "CNY",
    canConfirm =
      canCheck &&
      row.source === "newapi" &&
      row.business === "subscription" &&
      (row.review || row.statement_ref);
  const info = [
    ["来源", sources[row.source]],
    ["账务日期", row.day],
    ["收款时间", row.paid_at ? timestamp(row.paid_at) : ""],
    ["订单号", row.ref],
    ["用户", row.uid ? "#" + row.uid : ""],
    ["业务", { subscription: "订阅", topup: "充值" }[row.business]],
    [
      "金额",
      row.currency === "CNY"
        ? money(row.amount_cents)
        : (row.wallet_amount || num(row.amount_cents / 100)) + " " + row.currency,
    ],
    ["支付对账单凭据", row.statement_ref],
    ["摘要", row.note],
    ["交易对方", row.counterparty],
    ["付款人", row.payer],
  ].filter((t) => t[1]);
  modal(
    "账目详情",
    `<div class="wide detail" style="padding:0;overflow-wrap:anywhere">${info.map(([k, v]) => `<div class="line"><span>${k}</span><strong>${esc(v)}</strong></div>`).join("")}${row.legacy_id ? `<p>原账本序号 #${row.legacy_id}</p>` : ""}${changes.map((c) => `<p>${timestamp(c.at)} · ${esc(c.operator)} · ${esc({ matched: "订单匹配", received: "收款", created: "创建", void: "作废", reconcile: "确认手续费", refresh: "导入变更", confirm_receipt: "核实支付对账单", revoke_receipt: "撤销实付核对", flagged: "标记待复核" }[c.action])} ${esc(c.reason)}</p>`).join("")}</div>${canConfirm ? `<button type="button" id="statement">${row.statement_ref ? "撤销实付核对" : "凭对账单核实实付"}</button>` : ""}${canVoid ? '<button type="button" class="danger" id="void">作废账目</button>' : ""}${canCheck ? '<button type="button" id="fee">核对手续费</button>' : ""}`,
    null,
  );
  const edit = (action) =>
    modal(
      action === "void" ? "确认作废账目" : "核对手续费",
      `<p class="wide">${action === "void" ? "作废后保留操作记录，金额将从汇总中扣除。" : "以支付方实际收取的手续费为准。"}</p>` +
        (action === "void"
          ? ""
          : feeInput(row.fee_confirmed ? (row.fee_cents / 100).toFixed(2) : "")) +
        reason,
      async (values) => {
        await api(`/api/entries/${encodeURIComponent(key)}`, {
          ...values,
          revision: row.revision,
          action,
        });
        toast("账目已更新");
        await load();
      },
      "确认",
    );
  if (canConfirm)
    $("#statement").onclick = () => {
      const revoke = !!row.statement_ref;
      modal(
        revoke ? "撤销实付核对" : "核实支付方对账单",
        (revoke
          ? '<p class="wide">撤销后，依赖这份凭证的收益会重新进入待核对状态。</p>'
          : '<p class="wide">请根据支付方对账单填写原始实付金额和交易流水号。只有金额与订单一致且权益唯一对应时，才会重算相关日期。</p><label>实付金额（元）<input name="amount" required inputmode="decimal"></label><label>支付流水号<input name="statement_ref" required minlength="6" maxlength="100"></label>') +
          reason,
        async (values) => {
          await api(`/api/entries/${encodeURIComponent(key)}`, {
            ...values,
            revision: row.revision,
            action: revoke ? "revoke_receipt" : "confirm_receipt",
          });
          await load();
          toast("实付核对记录已更新");
        },
        "保存核对记录",
      );
    };
  if (canVoid) $("#void").onclick = () => edit("void");
  if (canCheck) $("#fee").onclick = () => edit("reconcile");
}
content.addEventListener("click", (e) => {
  const btn = e.target.closest("button");
  if (!btn) return;
  if (btn.dataset.id) detail(btn.dataset.id).catch((e) => toast(e.message));
  if (btn.dataset.order) {
    from = to = btn.dataset.when;
    range = "";
    history.pushState(null, "", "#ledger");
    load()
      .then(() => {
        const row = data?.entries.find((r) => r.ref === btn.dataset.order);
        if (row) return detail(row.key);
      })
      .catch((e) => toast(e.message));
  }
  if (btn.dataset.day) {
    from = to = btn.dataset.day;
    range = "";
    history.pushState(null, "", "#usage");
    load();
    window.scrollTo(0, 0);
  }
});
$("#dates").onclick = () =>
  modal(
    "选择日期",
    dateInput("开始日期", "start", from) +
      dateInput("结束日期", "end", to) +
      '<small class="wide">按北京时间统计，最多可查询 366 天。</small>',
    async (f) => {
      if (f.start > f.end || shift(f.start, 365) < f.end) throw Error("日期区间不正确");
      range = "";
      from = f.start;
      to = f.end;
      await load();
    },
    "应用",
  );
$(".range").onclick = (e) => {
  const key = e.target.dataset.range;
  if (!key) return;
  range = key;
  to = today();
  from = range === "month" ? to.slice(0, 8) + "01" : shift(to, 1 - Number(range));
  load();
};
$("#refresh").onclick = load;
$("#export").onclick = () => {
  const csv = exportRows
    .map((row) =>
      row
        .map((c) => {
          let v = String(c);
          if (/^[\s\u0000-\u001f]*[=+@-]/.test(v) && !/^-?[\d,.]+$/.test(v)) v = "'" + v;
          return `"${v.replaceAll('"', '""')}"`;
        })
        .join(","),
    )
    .join("\r\n");
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob(["\ufeff", csv], { type: "text/csv;charset=UTF-8" }));
  a.download = `AiProxy-${pages[view]}-${from}-${to}.csv`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
};
window.onhashchange = () => {
  render();
  window.scrollTo(0, 0);
};
window.onresize = () => {
  if (data && view === "home") draw(data.days);
};
load();

window.addEventListener("pageshow", (event) => { if (event.persisted) location.reload(); });
