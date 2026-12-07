import { Toaster as Sonner, type ToasterProps } from "sonner";

/**
 * 桌面端 Toaster。
 * 不接 next-themes：本应用跟随 prefers-color-scheme（顶栏的外观切换经 MyGo 改的也是它）。
 *
 * theme 必须给 "system"：不给时 sonner 按浅色画，深色下说明文字是 #3f3f3f 几乎看不见。
 * 按钮与说明文字再用主题 token 覆盖——sonner 默认的按钮是「前景色当底色」的反色块，
 * 深色下成了刺眼的白块，与应用里其他按钮也不是一套。
 */
function Toaster(props: ToasterProps) {
  return (
    <Sonner
      theme="system"
      className="toaster group"
      position="bottom-right"
      style={
        {
          "--normal-bg": "var(--popover)",
          "--normal-text": "var(--popover-foreground)",
          "--normal-border": "var(--border)",
        } as React.CSSProperties
      }
      toastOptions={{
        classNames: {
          description: "text-muted-foreground!",
          actionButton:
            "h-7! rounded-md! px-3! bg-primary! text-primary-foreground! transition-colors! hover:bg-primary/85!",
          cancelButton:
            "h-7! rounded-md! px-3! bg-transparent! text-muted-foreground! transition-colors! hover:bg-accent! hover:text-foreground!",
        },
      }}
      {...props}
    />
  );
}

export { Toaster };
