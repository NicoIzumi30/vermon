import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";

export default defineConfig({
  root: "frontend",
  base: "/static/",
  plugins: [
    vue(),
    {
      name: "terminal-csp",
      enforce: "pre",
      transform(code, id) {
        if (!id.endsWith("/@xterm/xterm/lib/xterm.js")) return;
        const create = 'this._document.createElement("style")';
        if (code.split(create).length !== 3)
          throw Error("Review xterm styles after upgrade");
        return code.replaceAll(
          create,
          "Object.assign(" +
            create +
            ',{nonce:document.querySelector("script[nonce]").nonce})',
        );
      },
    },
  ],
  build: { outDir: "../web/static", emptyOutDir: true, modulePreload: false },
});
