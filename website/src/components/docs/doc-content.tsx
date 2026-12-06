import { useNavigate } from "@tanstack/react-router"
import * as React from "react"

import { copyText, markCopied } from "@/lib/copy"
import { useLanguage } from "@/lib/i18n"
import { localePath } from "@/lib/locale"
import { cn } from "@/lib/utils"

/** A page rendered from markdown: its links navigate within the site, and its code blocks copy. */
export function DocContent({ html, className }: { html: string; className?: string }) {
  const ref = React.useRef<HTMLDivElement>(null)
  const navigate = useNavigate()
  const lang = useLanguage()

  React.useEffect(() => {
    const el = ref.current
    if (!el) return
    function onClick(e: MouseEvent) {
      const target = e.target as Element
      const copy = target.closest<HTMLButtonElement>(".copy-button")
      if (copy) {
        const code = copy.closest(".code-block")?.querySelector("pre")?.textContent ?? ""
        void copyText(code).then((ok) => ok && markCopied(copy))
        return
      }
      const a = target.closest("a")
      if (!a || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
      const url = new URL(a.href)
      if (url.origin !== location.origin || a.target) return
      e.preventDefault()
      void navigate({ href: localePath(lang, url.pathname) + url.search + url.hash })
    }
    el.addEventListener("click", onClick)
    return () => el.removeEventListener("click", onClick)
  }, [navigate, lang])

  return <div ref={ref} className={cn("prose-docs", className)} dangerouslySetInnerHTML={{ __html: html }} />
}
