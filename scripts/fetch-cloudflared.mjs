/**
 * 下载 cloudflared 到 binaries/，由 Go 的 //go:embed 编进主程序（不变量 4）。
 *
 * 存在原因：二进制约 53 MB，不入库（见 .gitignore）。构建前跑一次即可，
 * 已存在时跳过下载。文件名按 Go 的 GOOS-GOARCH 命名，与 embed_engine_*.go 对应。
 *
 * 用法：
 *   bun scripts/fetch-cloudflared.mjs          # 下载最新版
 *   bun scripts/fetch-cloudflared.mjs 2026.9.0 # 指定版本
 *   bun scripts/fetch-cloudflared.mjs --local  # 从本机已安装的 cloudflared 复制
 *
 * 拿到原始二进制后接着压成 .zst（scripts/pack-engine.mjs），编进程序的是压缩版。
 */
import { execFileSync } from "node:child_process";
import { createWriteStream, existsSync, mkdirSync, copyFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { Readable } from "node:stream";
import { pipeline } from "node:stream/promises";
import { fileURLToPath } from "node:url";

import { packEngines } from "./pack-engine.mjs";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");
const BIN_DIR = join(ROOT, "binaries");

/** 与 Go 一致的平台名：GOOS-GOARCH */
function goPlatform() {
  const os = { win32: "windows", darwin: "darwin", linux: "linux" }[process.platform];
  const arch = { x64: "amd64", arm64: "arm64" }[process.arch];
  if (!os || !arch) throw new Error(`不支持的平台：${process.platform}-${process.arch}`);
  return `${os}-${arch}`;
}

/** cloudflared 官方发布产物名。官方产物恰好也按 GOOS-GOARCH 命名 */
function assetName(platform) {
  if (platform.startsWith("darwin")) {
    // macOS 官方只发 .tgz，需要额外解包，这里先不自动处理
    throw new Error(`macOS 请手动下载并解包 cloudflared-${platform}.tgz 到 binaries/`);
  }
  return `cloudflared-${platform}${platform.startsWith("windows") ? ".exe" : ""}`;
}

async function main() {
  const args = process.argv.slice(2);
  const platform = goPlatform();
  const target = join(BIN_DIR, assetName(platform));

  mkdirSync(BIN_DIR, { recursive: true });

  if (args.includes("--local")) {
    const which = process.platform === "win32" ? "where" : "which";
    const src = execFileSync(which, ["cloudflared"], { encoding: "utf8" })
      .split(/\r?\n/)[0]
      .trim();
    if (!src) throw new Error("本机未找到 cloudflared");
    copyFileSync(src, target);
    console.log(`已从本机复制：${src} -> ${target}`);
    return;
  }

  if (existsSync(target)) {
    console.log(`已存在，跳过下载：${target}`);
    console.log("需要重新下载时先删除该文件。");
    return;
  }

  const version = args.find((a) => !a.startsWith("--")) ?? "latest";
  const tag = version === "latest" ? "latest/download" : `download/${version}`;
  const url = `https://github.com/cloudflare/cloudflared/releases/${tag}/${assetName(platform)}`;

  console.log(`下载 ${url}`);
  const res = await fetch(url, { redirect: "follow" });
  if (!res.ok) throw new Error(`下载失败：HTTP ${res.status}`);

  await pipeline(Readable.fromWeb(res.body), createWriteStream(target));
  console.log(`已保存：${target}`);
}

main()
  .then(packEngines)
  .catch((e) => {
    console.error(String(e.message ?? e));
    process.exit(1);
  });
