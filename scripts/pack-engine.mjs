/**
 * 把 binaries/ 里的 cloudflared 压成 zstd，供 //go:embed 编进主程序（不变量 4）。
 *
 * 存在原因：原始二进制约 53 MB，占了程序体积的八成；zstd 19 级压到约 14 MB。
 * 运行时第一次释放引擎时再解压落盘（internal/tunnel/cloudflared.go 的 ExtractEmbedded）。
 *
 * 源文件比 .zst 新或 .zst 不存在时才重新压缩（19 级约需 20 秒），否则跳过。
 * `bun run dev`、`bun run build` 与 fetch-cloudflared.mjs 都会先跑它。
 *
 * 用法：bun scripts/pack-engine.mjs
 */
import { existsSync, readdirSync, statSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");
const BIN_DIR = join(ROOT, "binaries");

/** 19 级：解压窗口 8 MB，解压时内存占用小；再往上收益很小、窗口却成倍变大 */
const LEVEL = 19;

/** zstd 帧头里是否带了解压后大小——Go 侧靠它判断已释放的引擎是否需要重写 */
function hasContentSize(zst) {
  const magic = zst[0] === 0x28 && zst[1] === 0xb5 && zst[2] === 0x2f && zst[3] === 0xfd;
  const fcsFlag = zst[4] >> 6;
  const singleSegment = (zst[4] >> 5) & 1;
  return magic && (fcsFlag !== 0 || singleSegment === 1);
}

export async function packEngines() {
  if (!existsSync(BIN_DIR)) return;
  const sources = readdirSync(BIN_DIR).filter(
    (f) => f.startsWith("cloudflared-") && !f.endsWith(".zst") && !f.endsWith(".tmp"),
  );
  for (const name of sources) {
    const src = join(BIN_DIR, name);
    const out = `${src}.zst`;
    if (existsSync(out) && statSync(out).mtimeMs >= statSync(src).mtimeMs) continue;

    const started = performance.now();
    const raw = await Bun.file(src).bytes();
    const zst = Bun.zstdCompressSync(raw, { level: LEVEL });
    if (!hasContentSize(zst)) throw new Error(`压缩结果缺少解压后大小：${name}`);
    await Bun.write(out, zst);
    const mb = (n) => (n / 1024 / 1024).toFixed(1);
    const secs = ((performance.now() - started) / 1000).toFixed(1);
    console.log(`已压缩 ${name}：${mb(raw.length)} MB → ${mb(zst.length)} MB（${secs}s）`);
  }
}

if (import.meta.main) {
  packEngines().catch((e) => {
    console.error(String(e.message ?? e));
    process.exit(1);
  });
}
