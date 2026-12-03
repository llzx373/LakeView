// 让 `node --test` 能加载 .tsx 测试入口：仅映射扩展名，不做 JSX 转换。
// 因此 .tsx 测试文件不写 JSX，组件本体通过 Vite 的 ssrLoadModule 加载（与现有测试一致）。
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { registerHooks } from 'node:module';

registerHooks({
  load(url, context, nextLoad) {
    if (url.startsWith('file:') && url.endsWith('.tsx')) {
      return { format: 'module-typescript', source: readFileSync(fileURLToPath(url), 'utf8'), shortCircuit: true };
    }
    return nextLoad(url, context);
  },
});
