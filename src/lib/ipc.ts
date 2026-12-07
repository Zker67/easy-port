import { isCallError } from "mygo-runtime";

/**
 * 调用 Go 侧方法的统一出口：把 MyGo 的 CallError 收敛成纯文本。
 *
 * Go 侧返回的 error 已是本地化的用户可读文案（每条都回答「我现在该做什么」）。
 * CallError 的 `String(err)` 会带上 `CallError:` 前缀，直接 toast 出去很难看，
 * 所以在这一层取出 `message` 再抛——各 hook 的 `onError: String(err)` 因此不用改。
 */
export async function call<T>(p: Promise<T>): Promise<T> {
  try {
    return await p;
  } catch (err) {
    throw isCallError(err) ? err.message : err instanceof Error ? err.message : String(err);
  }
}
