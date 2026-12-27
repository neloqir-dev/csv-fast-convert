"use strict";
// 画面の動き。変換そのものは csvconv.wasm（Go のプログラム）がする。
(function () {
  const $ = (id) => document.getElementById(id);
  let input = null;
  let inputName = "";
  let urls = [];

  function setReady(ready) {
    for (const id of ["sample", "file", "big", "run"]) $(id).disabled = !ready;
  }

  function mb(n) { return (n / 1e6).toFixed(1) + " MB"; }

  function parseCSV(text, limit) {
    // 画面に出すためだけの簡単な読み方（引用符と、値の中の改行に対応）
    const rows = [];
    let row = [], cur = "", q = false;
    for (let i = 0; i < text.length && rows.length < limit; i++) {
      const c = text[i];
      if (q) {
        if (c === '"') { if (text[i + 1] === '"') { cur += '"'; i++; } else q = false; }
        else cur += c;
      } else if (c === '"') q = true;
      else if (c === ",") { row.push(cur); cur = ""; }
      else if (c === "\n") { row.push(cur.replace(/\r$/, "")); rows.push(row); row = []; cur = ""; }
      else cur += c;
    }
    if ((cur || row.length) && rows.length < limit) { row.push(cur); rows.push(row); }
    return rows;
  }

  // 右寄せにする列（数の列）。決まりの JSON の int の列と、集計の数の列
  function numberColumns() {
    try {
      const c = JSON.parse($("config").value);
      return new Set([...(c.columns || []).filter((x) => x.type === "int").map((x) => x.name), "行数", "行"]);
    } catch (_) {
      return new Set(["行数", "行"]);
    }
  }

  function fillTable(table, text, limit) {
    const nums = numberColumns();
    table.textContent = "";
    const rows = parseCSV(text.replace(/^﻿/, ""), limit + 1);
    if (rows.length <= 1) {
      const tr = table.insertRow();
      tr.insertCell().textContent = "ありません";
      return;
    }
    const right = rows[0].map((h) => nums.has(h));
    rows.forEach((r, i) => {
      const tr = i === 0 ? table.createTHead().insertRow() : (table.tBodies[0] || table.createTBody()).insertRow();
      r.forEach((v, j) => {
        const cell = document.createElement(i === 0 ? "th" : "td");
        cell.textContent = v;
        if (right[j]) cell.className = "num";
        tr.appendChild(cell);
      });
    });
  }

  function download(name, data, type) {
    const url = URL.createObjectURL(new Blob([data], { type }));
    urls.push(url);
    const a = document.createElement("a");
    a.href = url;
    a.download = name;
    a.textContent = name + " を保存";
    a.className = "button";
    $("downloads").appendChild(a);
  }

  function run() {
    if (!input) return;
    urls.forEach(URL.revokeObjectURL);
    urls = [];
    $("downloads").textContent = "";
    $("result").hidden = false;
    $("error").hidden = true;
    $("stats").textContent = "変換しています…";
    setTimeout(() => {
      const r = globalThis.csvconvConvert(input, $("config").value);
      if (r.error) {
        $("stats").textContent = "";
        $("error").textContent = "止めました：" + r.error;
        $("error").hidden = false;
        for (const id of ["out", "errs", "sum"]) $(id).textContent = "";
        return;
      }
      const s = r.stats;
      const sec = r.ms / 1000;
      $("stats").textContent =
        `${s.rows.toLocaleString()} 行（${mb(s.bytes)}・${s.encoding === "shift_jis" ? "Shift_JIS" : "UTF-8"}）を ${sec < 0.1 ? "0.1 秒未満" : sec.toFixed(2) + " 秒"}で変換：` +
        `書いた ${s.written.toLocaleString()}・飛ばした（取消） ${s.skipped.toLocaleString()}・はじいた ${s.rejected.toLocaleString()}` +
        (s.invalidBytes ? `・読めなかったバイト ${s.invalidBytes}` : "") + "（このブラウザの中で測った時間）" +
        (r.warnings ? "　注意：" + r.warnings : "");
      const outText = r.outputEncoding === "shift_jis" ? globalThis.csvconvDecode(r.output) : new TextDecoder().decode(r.output);
      fillTable($("out"), outText, 20);
      const td = new TextDecoder(); // 画面に出すときは BOM を落としてよい（保存するファイルには残る）
      fillTable($("errs"), td.decode(r.errors), 50);
      fillTable($("sum"), td.decode(r.summary), 20);
      download("uriage.csv", r.output, "text/csv");
      if (s.rejected) download("uriage.errors.csv", r.errors, "text/csv;charset=utf-8");
      if (r.summary.length) download("uriage.summary.csv", r.summary, "text/csv;charset=utf-8");
    }, 30);
  }

  async function start() {
    $("config").value = await (await fetch("config.json")).text();
    const go = new Go();
    const res = await WebAssembly.instantiateStreaming(fetch("csvconv.wasm"), go.importObject);
    addEventListener("csvconv-ready", () => {
      setReady(true);
      if (location.hash === "#sample") $("sample").click(); // 画面の画像を撮るとき用
    }, { once: true });
    go.run(res.instance);
  }

  $("sample").addEventListener("click", async () => {
    input = new Uint8Array(await (await fetch("sample-pos-sjis.csv")).arrayBuffer());
    inputName = "見本のデータ";
    $("source").textContent = `見本のデータ（架空のレジ・Shift_JIS・${input.length.toLocaleString()} バイト）を読みこみました。`;
    run();
  });
  $("file").addEventListener("change", async (e) => {
    const f = e.target.files[0];
    if (!f) return;
    input = new Uint8Array(await f.arrayBuffer());
    inputName = f.name;
    $("source").textContent = `「${f.name}」（${input.length.toLocaleString()} バイト）を読みこみました。送ってはいません。`;
    run();
  });
  $("big").addEventListener("click", () => {
    const n = Number($("rows").value);
    $("source").textContent = `${n.toLocaleString()} 行の架空のデータを作っています…`;
    setTimeout(() => {
      input = globalThis.csvconvGen(n, 1);
      $("source").textContent = `${n.toLocaleString()} 行の架空のデータ（Shift_JIS・${mb(input.length)}）を作りました。`;
      run();
    }, 30);
  });
  $("run").addEventListener("click", run);

  start().catch((e) => {
    $("source").textContent = "読みこめませんでした：" + e.message + "（ファイルを直接開いたときは、http.server などで開いてください）";
  });
})();
