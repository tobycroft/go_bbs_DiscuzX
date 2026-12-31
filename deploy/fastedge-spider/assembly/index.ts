/**
 * Gcore FastEdge CDN 应用（Proxy-Wasm / AssemblyScript）
 *
 * 作用：在 CDN 边缘按 User-Agent 把搜索引擎 Spider 的页面请求改写到后端
 * /v1/spider/* 路径，普通用户仍走原始路径（Vue SPA）。
 *
 * 与 Web2027 Nginx Rewrite 的分流规则保持一致：
 *   /thread/<digits>          -> /v1/spider/thread/<digits>
 *   /forum/<digits>           -> /v1/spider/forum/<digits>
 *   /thread-<digits>*.html    -> /v1/spider/thread/<digits>
 *   /forum-<digits>*.html     -> /v1/spider/forum/<digits>
 *   /index.html|/forum.php|/index.php -> /v1/spider/legacy（保留 query）
 *   /                         -> /v1/spider/
 *
 * 其他路径（/v1/*、/assets/*、/sitemap*、/robots.txt 等）一律不改。
 * 只改 request.path，不改 request.query，也不改 Host。
 * Nginx 侧现有 UA 分流规则建议保留作为兜底；改写到 /v1/spider/* 后
 * 不会二次命中 Nginx 的 ^/thread/ 等重写规则，两者兼容。
 */
export * from "@gcoredev/proxy-wasm-sdk-as/assembly/proxy";
import {
  RootContext,
  Context,
  registerRootContext,
  FilterHeadersStatusValues,
  stream_context,
  get_property,
  set_property,
} from "@gcoredev/proxy-wasm-sdk-as/assembly";

const SPIDER_KEYWORDS: string[] = [
  "googlebot",
  "google-inspectiontool",
  "bingbot",
  "bingpreview",
  "msnbot",
  "baiduspider",
  "yandexbot",
  "duckduckbot",
  "sogou",
  "360spider",
  "bytespider",
  "applebot",
  "slurp",
  "exabot",
  "facebot",
  "ia_archiver",
  "semrushbot",
  "ahrefsbot",
  "mj12bot",
  "dotbot",
  "petalbot",
];

class SpiderSplitRoot extends RootContext {
  createContext(context_id: u32): Context {
    return new SpiderSplitContext(context_id, this);
  }
}

class SpiderSplitContext extends Context {
  constructor(context_id: u32, root_context: SpiderSplitRoot) {
    super(context_id, root_context);
  }

  onRequestHeaders(a: u32, end_of_stream: bool): FilterHeadersStatusValues {
    let ua = stream_context.headers.request.get("user-agent").toLowerCase();
    if (!isSpider(ua)) {
      return FilterHeadersStatusValues.Continue;
    }

    let raw = get_property("request.path");
    if (raw.byteLength == 0) {
      return FilterHeadersStatusValues.Continue;
    }
    let path = String.UTF8.decode(raw);
    // /forum.php?mod=viewthread&tid=21 这类旧链接由后端 /v1/spider/legacy 解析 query，
    // 这里不改 request.query，只把 path 指到 legacy 路由。
    let target = spiderTarget(path);
    if (target.length > 0) {
      set_property("request.path", String.UTF8.encode(target));
    }
    return FilterHeadersStatusValues.Continue;
  }
}

function isSpider(uaLower: string): bool {
  for (let i = 0; i < SPIDER_KEYWORDS.length; i++) {
    if (uaLower.indexOf(SPIDER_KEYWORDS[i]) >= 0) {
      return true;
    }
  }
  return false;
}

function isDigits(s: string): bool {
  if (s.length == 0) {
    return false;
  }
  for (let i = 0; i < s.length; i++) {
    let code = s.charCodeAt(i);
    if (code < 48 || code > 57) {
      return false;
    }
  }
  return true;
}

// legacyHtmlId 解析 /thread-21-1-1.html、/forum-3-2.html 等旧 Discuz 静态链接的首段数字 ID。
function legacyHtmlId(p: string, prefix: string): string {
  if (!p.startsWith(prefix) || !p.endsWith(".html")) {
    return "";
  }
  let body = p.substring(prefix.length, p.length - 5);
  let end = body.indexOf("-");
  if (end >= 0) {
    body = body.substring(0, end);
  }
  return isDigits(body) ? body : "";
}

function spiderTarget(path: string): string {
  let p = path;
  if (p.length > 1 && p.charAt(p.length - 1) == "/") {
    p = p.substring(0, p.length - 1);
  }
  if (p == "/" || p == "/index.html") {
    return "/v1/spider/";
  }
  if (p == "/forum.php" || p == "/index.php") {
    // query（mod/tid/fid）保持不动，由后端 /v1/spider/legacy 统一解析。
    return "/v1/spider/legacy";
  }
  if (p.startsWith("/thread/")) {
    let id = p.substring(8);
    if (isDigits(id)) {
      return "/v1/spider/thread/" + id;
    }
  }
  if (p.startsWith("/forum/")) {
    let id = p.substring(7);
    if (isDigits(id)) {
      return "/v1/spider/forum/" + id;
    }
  }
  let tid = legacyHtmlId(p, "/thread-");
  if (tid.length > 0) {
    return "/v1/spider/thread/" + tid;
  }
  let fid = legacyHtmlId(p, "/forum-");
  if (fid.length > 0) {
    return "/v1/spider/forum/" + fid;
  }
  return "";
}

registerRootContext((context_id: u32): SpiderSplitRoot => {
  return new SpiderSplitRoot(context_id);
}, "gcore_spider_seo_split");
