import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";

const bridgeDir = join(import.meta.dir, "../../../internal/bridge");

describe("WebView 69 / ES2018 compatibility", () => {
  for (const name of ["bridge.js", "console.js"]) {
    test(`${name} uses no post-ES2018 syntax`, () => {
      const code = readFileSync(join(bridgeDir, name), "utf8");
      // Optional chaining (?.) and nullish coalescing (??): Chrome 80+
      expect(code).not.toMatch(/\?\./);
      expect(code).not.toMatch(/\?\?/);
      // Logical assignment (||=, &&=, ??=): Chrome 85+
      expect(code).not.toMatch(/(?:\|\||&&|\?\?)=/);
      // Public class fields (class X { field; }): Chrome 72+
      expect(code).not.toMatch(/\bclass\s+[A-Za-z_][\w$]*(?:\s+extends\s+[A-Za-z_$][\w$]*)?\s*\{(?!constructor\b)/);
      // Unguarded globalThis (Chrome 71+): any mention must be guarded by typeof
      for (const m of code.matchAll(/\bglobalThis\b/g)) {
        const before = code.slice(Math.max(0, m.index! - 40), m.index!);
        if (before.endsWith("typeof ")) continue;
        expect(before).toContain("typeof globalThis");
      }
    });
  }

  test("bridge.js installs window.mygo over window.mygoAndroid without modern DOM APIs", () => {
    const bridgeCode = readFileSync(join(bridgeDir, "bridge.js"), "utf8");
    const posted: string[] = [];
    const listeners = new Map<string, ((...args: any[]) => void)[]>();
    const styleEl = { textContent: "", isConnected: false };
    const head = {
      appended: [] as any[],
      append(el: any) {
        this.appended.push(el);
        el.isConnected = true;
      },
      querySelectorAll: () => [],
    };
    const doc: any = {
      readyState: "complete",
      head,
      documentElement: {
        attrs: new Set<string>(),
        toggleAttribute(name: string, force?: boolean) {
          const on = force !== undefined ? force : !this.attrs.has(name);
          if (on) this.attrs.add(name);
          else this.attrs.delete(name);
          return on;
        },
      },
      createElement: () => styleEl,
      addEventListener(type: string, fn: any) {
        const list = listeners.get(type) || [];
        list.push(fn);
        listeners.set(type, list);
      },
    };
    const win: any = {
      mygoAndroid: { postMessage: (m: string) => posted.push(m) },
      addEventListener(type: string, fn: any) {
        const list = listeners.get(type) || [];
        list.push(fn);
        listeners.set(type, list);
      },
    };
    win.top = win;
    const cfg = { platform: "android", windowId: 1, version: "1.0.0-test", secret: "sec:", locale: "en", dir: "ltr" };

    // Simulate the Android fallbackInitBundle wrapper running twice (HTML <script src> + onPageStarted).
    let preloadRuns = 0;
    const runBundle = new Function(
      "window",
      "document",
      "MutationObserver",
      "CSS",
      "__MYGO_CONFIG__",
      "onPreload",
      `if(!window[Symbol.for('mygo.android.init')]){\n` +
        `window[Symbol.for('mygo.android.init')]=1;\n` +
        `{if(window===window.top){${bridgeCode}}}\n` +
        `{if(window===window.top){onPreload();}}\n` +
        `}`,
    );
    class FakeObserver {
      observe() {}
    }

    runBundle(win, doc, FakeObserver, undefined, cfg, () => preloadRuns++);
    runBundle(win, doc, FakeObserver, undefined, cfg, () => preloadRuns++);

    expect(preloadRuns).toBe(1);
    expect(typeof win.mygo).toBe("object");
    expect(typeof win.mygo.call).toBe("function");
    expect(win.mygo.platform).toBe("android");

    win.mygo.call("Greeter.Greet", "Ada");
    expect(posted.some((m) => m.startsWith("sec:") && m.includes('"m":"Greeter.Greet"'))).toBe(true);
  });
});
