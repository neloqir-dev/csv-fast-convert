// デモ（docs/）が、コマンドと同じ結果を出すかを確かめる。
//   node --test tests/
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, mkdtempSync, rmSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const docs = join(root, "docs");

async function loadWasm() {
  await import(join(docs, "wasm_exec.js"));
  const go = new globalThis.Go();
  const { instance } = await WebAssembly.instantiate(readFileSync(join(docs, "csvconv.wasm")), go.importObject);
  go.run(instance);
  for (let i = 0; i < 100 && !globalThis.csvconvConvert; i++) await new Promise((r) => setTimeout(r, 10));
  assert.ok(globalThis.csvconvConvert, "wasm が動かない");
}

test("デモとコマンドが、見本のデータで同じ結果を出す", async () => {
  await loadWasm();
  const input = readFileSync(join(docs, "sample-pos-sjis.csv"));
  const config = readFileSync(join(docs, "config.json"), "utf8");
  const r = globalThis.csvconvConvert(new Uint8Array(input), config);
  assert.equal(r.error, undefined);
  assert.equal(r.stats.rows, 2000);
  assert.equal(r.stats.encoding, "shift_jis");

  const dir = mkdtempSync(join(tmpdir(), "csvconv-"));
  try {
    const env = { ...process.env, GOPROXY: "off", GOFLAGS: "-mod=mod" };
    execFileSync("go", ["run", "./cmd/csvconv", "convert", "-config", join(docs, "config.json"),
      "-in", join(docs, "sample-pos-sjis.csv"), "-out", join(dir, "out.csv")], { cwd: root, env, stdio: "pipe" });
    // 保存されるファイルが、BOM も含めてバイト単位で同じか
    assert.ok(Buffer.from(r.output).equals(readFileSync(join(dir, "out.csv"))), "売上の表がちがう");
    assert.ok(Buffer.from(r.summary).equals(readFileSync(join(dir, "out.summary.csv"))), "集計がちがう");
    assert.ok(Buffer.from(r.errors).equals(readFileSync(join(dir, "out.errors.csv"))), "はじいた行がちがう");
    assert.equal(r.summary[0], 0xef, "集計の先頭に BOM がない");
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("デモの設定は examples と同じ・決まりの誤りは画面に出す", async () => {
  assert.equal(readFileSync(join(docs, "config.json"), "utf8"), readFileSync(join(root, "examples/pos-to-uriage.json"), "utf8"));
  await loadWasm();
  const r = globalThis.csvconvConvert(new Uint8Array([0x61]), '{"columns":[{"name":"a","type":"money"}]}');
  assert.match(r.error, /type は text/);
});

test("デモのページは外のサーバーを読まない", () => {
  const html = readFileSync(join(docs, "index.html"), "utf8") + readFileSync(join(docs, "app.js"), "utf8") + readFileSync(join(docs, "style.css"), "utf8");
  assert.doesNotMatch(html, /https?:\/\//);
});

test("デモの wasm に、変更の記録（commit）の番号が入っていない", () => {
  // 入っていると、commit のたびに中身が変わり、「デモのファイルが最新か」を確かめられない（build-demo.sh の -buildvcs=false）
  assert.equal(readFileSync(join(docs, "csvconv.wasm")).includes("vcs="), false);
});

test("同じ見出しが2つあるファイルは、デモでも知らせる", async () => {
  await loadWasm();
  const csv = "金額,金額\n100,999\n";
  const r = globalThis.csvconvConvert(new TextEncoder().encode(csv), '{"columns":[{"name":"金額","type":"int"}]}');
  assert.equal(r.error, undefined);
  assert.match(r.warnings, /「金額」が2つ以上あります/);
  assert.match(readFileSync(join(docs, "app.js"), "utf8"), /r\.warnings/);
});
