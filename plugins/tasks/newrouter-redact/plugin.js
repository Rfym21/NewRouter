const DEFAULT_CATEGORIES = ["api_key", "password", "private_key", "email", "phone", "id_card", "bank_card"];
const CATEGORIES = [...DEFAULT_CATEGORIES, "ipv4"];
const TITLES = [
  { en: "API keys and tokens", zh: "API 密钥和令牌" },
  { en: "Passwords and connection strings", zh: "密码与连接串" },
  { en: "Private keys", zh: "私钥" },
  { en: "Email addresses", zh: "邮箱地址" },
  { en: "Phone numbers", zh: "电话号码" },
  { en: "ID card numbers", zh: "身份证号" },
  { en: "Bank card numbers", zh: "银行卡号" },
  { en: "IPv4 addresses", zh: "IPv4 地址" },
];
const DEFAULT_MODEL_CATEGORIES = ["private_person", "private_address", "private_date", "email", "phone", "account", "payment_card", "common_secret"];
const MODEL_CATEGORIES = [...DEFAULT_MODEL_CATEGORIES, "ip_address", "url"];
const MODEL_TITLES = [
  { en: "Personal names", zh: "人名" },
  { en: "Private addresses", zh: "个人地址" },
  { en: "Private dates", zh: "个人日期" },
  TITLES[3],
  TITLES[4],
  { en: "Account identifiers", zh: "账号标识" },
  { en: "Payment cards", zh: "支付卡" },
  { en: "Common secrets", zh: "通用密钥" },
  { en: "IP addresses", zh: "IP 地址" },
  { en: "URLs", zh: "网址" },
];
const MODEL_ONLY = MODEL_CATEGORIES.filter((category) => !CATEGORIES.includes(category));
const POLICY_CATEGORIES = [...CATEGORIES, ...MODEL_ONLY, "term", "custom"];
const ACTION = {
  type: "string",
  title: { en: "Action", zh: "命中动作" },
  enum: ["mask", "warn", "block"],
  enumTitles: [
    { en: "Replace and restore", zh: "替换并还原" },
    { en: "Warn and send unchanged", zh: "提醒并原样发送" },
    { en: "Block the request", zh: "拦截请求" },
  ],
};

export const meta = {
  apiVersion: 1,
  key: "newrouter-redact",
  name: { en: "NewRouter reversible redaction", zh: "NewRouter 可逆脱敏" },
  description: {
    en: "Uses local AstrLink Guard and rules to mask request text and restore placeholders in replies and tool calls for this request",
    zh: "使用本地 AstrLink Guard 模型与规则替换敏感文本，在本次请求的回复和工具调用中还原占位符",
  },
  version: "1.0.0",
  author: { name: "NewRouter" },
  configSchema: {
    type: "object",
    properties: {
      model: {
        type: "string",
        title: { en: "Local AstrLink Guard model", zh: "本地 AstrLink Guard 模型" },
        description: {
          en: "Requests are blocked by default if the model is missing. Inference errors always block the request.",
          zh: "默认在模型未部署时拦截请求。推理失败时始终拦截。",
        },
        default: "required",
        enum: ["required", "auto", "off"],
        enumTitles: [
          { en: "Model and rules", zh: "模型和规则" },
          { en: "Use rules alone if the model is missing", zh: "模型未部署时仅使用规则" },
          { en: "Rules only", zh: "仅使用规则" },
        ],
      },
      modelCategories: {
        type: "array",
        title: { en: "Model labels", zh: "模型识别类型" },
        default: DEFAULT_MODEL_CATEGORIES,
        minItems: 1,
        uniqueItems: true,
        items: { type: "string", title: { en: "Type", zh: "类型" }, enum: MODEL_CATEGORIES, enumTitles: MODEL_TITLES },
      },
      categories: {
        type: "array",
        title: { en: "Built-in rules", zh: "内置规则" },
        description: { en: "IPv4 is off by default to avoid matching version numbers", zh: "IPv4 默认关闭，以免误匹配版本号" },
        default: DEFAULT_CATEGORIES,
        uniqueItems: true,
        items: { type: "string", title: { en: "Type", zh: "类型" }, enum: CATEGORIES, enumTitles: TITLES },
      },
      words: {
        type: "array",
        title: { en: "Private words", zh: "自定义脱敏词" },
        description: { en: "Literal text such as project names, including matches inside longer words", zh: "按原文匹配项目代号等内容，也匹配长词中的片段" },
        default: [],
        maxItems: 256,
        uniqueItems: true,
        items: { type: "string", title: { en: "Word", zh: "词条" }, minLength: 1, maxLength: 512 },
      },
      ignoreCase: {
        type: "boolean",
        title: { en: "Ignore case for private words", zh: "脱敏词忽略大小写" },
        default: false,
      },
      rules: {
        type: "array",
        title: { en: "Custom rules", zh: "自定义规则" },
        description: { en: "Regular expressions match the entire sensitive value", zh: "用正则表达式匹配完整敏感值" },
        default: [],
        maxItems: 32,
        items: {
          type: "object",
          title: { en: "Rule", zh: "规则" },
          required: ["pattern"],
          properties: {
            pattern: {
              type: "string",
              title: { en: "Regular expression", zh: "正则表达式" },
              format: "regex",
              minLength: 1,
              maxLength: 1024,
              examples: ["EMP-\\d{6}"],
            },
            action: {
              ...ACTION,
              description: { en: "Leave unset to use the custom rule action", zh: "不指定时遵循自定义规则的类型策略" },
            },
          },
        },
      },
      allow: {
        type: "array",
        title: { en: "Allowed values", zh: "原样发送的值" },
        description: { en: "Whole, case-sensitive values except private words", zh: "区分大小写并完整匹配，自定义脱敏词优先" },
        default: [],
        uniqueItems: true,
        maxItems: 256,
        items: { type: "string", title: { en: "Value", zh: "原值" }, minLength: 1, maxLength: 1024 },
      },
      actions: {
        type: "array",
        title: { en: "Actions by type", zh: "按类型设置动作" },
        description: { en: "Replaces matches unless a different action is selected", zh: "未指定动作时默认替换并还原" },
        default: [],
        maxItems: POLICY_CATEGORIES.length,
        items: {
          type: "object",
          title: { en: "Policy", zh: "策略" },
          required: ["category", "action"],
          properties: {
            category: {
              type: "string",
              title: { en: "Type", zh: "类型" },
              enum: POLICY_CATEGORIES,
              enumTitles: [
                ...TITLES,
                ...MODEL_ONLY.map((category) => MODEL_TITLES[MODEL_CATEGORIES.indexOf(category)]),
                { en: "Private words", zh: "自定义脱敏词" },
                { en: "Custom rules", zh: "自定义规则" },
              ],
            },
            action: { ...ACTION, default: "mask" },
          },
        },
      },
      strictAttachments: {
        type: "boolean",
        title: { en: "Block unchecked attachments", zh: "拦截无法完整检查的附件" },
        description: {
          en: "Rejects images, remote files, unreadable and truncated documents. Sensitive text in a file that cannot be rewritten always blocks the request",
          zh: "拒绝图片、远程文件、不可读或被截断的文档。无法改写的文件命中替换规则时始终拦截",
        },
        default: false,
      },
    },
  },
  samples: [
    {
      name: { en: "Repeated address", zh: "重复出现的邮箱" },
      lang: "en",
      format: "openai",
      body: { model: "gpt-4o-mini", messages: [{ role: "user", content: "Use team@example.org for both the sender and the reply address team@example.org." }] },
    },
    {
      name: { en: "Repeated address", zh: "重复出现的邮箱" },
      lang: "zh",
      format: "openai",
      body: { model: "gpt-4o-mini", messages: [{ role: "user", content: "发件地址用 team@example.org，回复地址也用 team@example.org。" }] },
    },
  ],
};

function validId(value) {
  const weights = [7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2];
  const check = [1, 0, "X", 9, 8, 7, 6, 5, 4, 3, 2];
  let sum = 0;
  for (let index = 0; index < weights.length; index++) sum += Number(value[index]) * weights[index];
  return String(check[sum % 11]) === value[17].toUpperCase();
}

function validCard(value) {
  const digits = value.replace(/[ -]/g, "");
  let sum = 0;
  for (let offset = 0; offset < digits.length; offset++) {
    const digit = Number(digits[digits.length - 1 - offset]) * (offset % 2 === 1 ? 2 : 1);
    sum += digit > 9 ? digit - 9 : digit;
  }
  return sum % 10 === 0;
}

const BUILTINS = [
  { category: "private_key", regex: /-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----[\s\S]+?-----END (?:[A-Z0-9]+ )*PRIVATE KEY-----/g },
  {
    category: "api_key",
    regex:
      /\b(?:(?:sk-|gh[opsur]_|github_pat_|glpat-|hf_|gsk_|xai-|npm_|xox[abposr]-)[A-Za-z0-9_-]{16,}|(?:AKIA|ASIA)[A-Z0-9]{16}|AIza[\w-]{35}|eyJ[\w-]{6,}\.[\w-]{6,}\.[\w-]{6,})(?![\w-])/g,
  },
  { category: "api_key", regex: /\bBearer[ \t]+([A-Za-z0-9._~+/-]{8,}=*)/gi, capture: true },
  { category: "password", regex: /\b[a-z][a-z0-9+.-]*:\/\/[^\s:@/]*:([^\s/@]+)@/gi, capture: true },
  {
    category: "email",
    regex: /\b[\w.%+-]{1,64}@[a-z0-9-]{1,63}(?:\.[a-z0-9-]{1,63}){0,8}\.[a-z]{2,24}\b/gi,
    valid: (value) => !/\.(?:png|jpe?g|gif|webp|svg)$/i.test(value),
  },
  { category: "id_card", regex: /\b[1-8]\d{5}(?:18|19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx]\b/g, valid: validId },
  { category: "bank_card", regex: /\b[2-6]\d{12,18}\b|\b[2-6]\d{3}(?:[ -]\d{4}){3}(?:[ -]\d{1,3})?\b/g, valid: validCard },
  { category: "phone", regex: /(?<![\w+])\+[1-9]\d{7,14}\b|\b1[3-9]\d(?:[ -]?\d{4}){2}\b/g },
  {
    category: "ipv4",
    regex: /(?<![\w.])(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(?!\w|\.\d)/g,
    valid: (value) => !/^(?:0|127)\./.test(value),
  },
];
const API_NAME = /(?:^|[_.-])(?:api[_-]?key|access[_-]?key(?:[_-]?id)?|(?:auth|access|refresh|session)?[_-]?token|authorization)$/i;
const PASSWORD_NAME = /(?:^|[_.-])(?:password|passwd|pwd|secret|secret[_-]?key|client[_-]?secret|secret[_-]?access[_-]?key)$/i;
const ASSIGNMENT = /\b([a-z][a-z0-9_.-]*)["']?\s*[:=]\s*(?=(?:"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)'|([^\s"'`,;{}\]]+)))/gi;
const MARKER = /\{\{NR_[A-Z][A-Z0-9_]{0,23}_[0-9a-f]{16}\}\}/g;

function policy(config) {
  const actions = new Map();
  for (const entry of config.actions || []) {
    if (actions.has(entry.category)) throw new Error("Only one action is allowed per category");
    actions.set(entry.category, entry.action);
  }
  const enabled = new Set(config.categories || DEFAULT_CATEGORIES);
  const rules = [];
  for (const word of config.words || []) {
    if (!word.trim()) throw new Error("Private words cannot consist of whitespace only");
    rules.push({ category: "term", regex: new RegExp(word.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), config.ignoreCase ? "gi" : "g") });
  }
  for (const entry of config.rules || []) {
    const source = entry.pattern;
    let regex;
    try {
      regex = source.startsWith("(?i)") ? new RegExp(source.slice(4), "gi") : new RegExp(source, "g");
    } catch {
      throw new Error("Invalid custom redaction expression");
    }
    if (regex.test("")) throw new Error("Custom redaction expressions must not match empty text");
    rules.push({ category: "custom", action: entry.action, regex });
  }
  rules.push(...BUILTINS.filter((rule) => enabled.has(rule.category)));
  return { rules, actions, enabled, allow: new Set(config.allow || []), labels: new Set(config.modelCategories || DEFAULT_MODEL_CATEGORIES) };
}

export function validateConfig(config) {
  policy(config);
}

const TEXT_FIELDS = new Set([
  "content",
  "text",
  "input",
  "prompt",
  "instructions",
  "system",
  "title",
  "context",
  "description",
  "query",
  "lyrics",
  "negative_prompt",
  "negativePrompt",
  "gpt_description_prompt",
  "reasoning_content",
  "reasoning",
  "summary",
  "thinking",
  "refusal",
  "transcript",
  "code",
]);
const CONTAINERS = new Set([
  "messages",
  "contents",
  "parts",
  "requests",
  "instances",
  "parameters",
  "systemInstruction",
  "system_instruction",
  "tool_calls",
  "function",
  "custom",
  "functionCall",
  "function_call",
  "functionResponse",
  "function_response",
  "session",
  "response",
  "item",
  "source",
]);
const SCHEMAS = new Set(["tools", "functions", "response_format", "responseSchema", "response_schema", "input_schema", "schema"]);
const SCHEMA_LITERALS = new Set(["enum", "const", "default", "examples", "example"]);
const MAX_PATCH_OPS = 512;
const MAX_EFFECTS = 32;
const FILE_REF = /^\[media:(\d+)\]$/;
const MEDIA_REF_IN_TEXT = /\[media:\d+\]/;

function escapePointer(value) {
  return String(value).replace(/~/g, "~0").replace(/\//g, "~1");
}

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function collectTextFields(value, path, fields, mode = "protocol", name = "") {
  if (typeof value === "string") {
    if (value !== "" && !FILE_REF.test(value) && mode !== "schema") fields.push({ path, text: value, name });
    return;
  }
  if (Array.isArray(value)) {
    for (let index = 0; index < value.length; index++) collectTextFields(value[index], path + "/" + index, fields, mode, name);
    return;
  }
  if (!isObject(value)) return;
  const signed = value.signature || value.encrypted_content || value.encryptedContent || value.thoughtSignature || value.thought_signature;
  if (mode === "protocol" && (value.type === "redacted_thinking" || (signed && ["thinking", "reasoning"].includes(value.type)))) return;
  for (const key of Object.keys(value)) {
    const item = value[key];
    let nextMode = "protocol";
    if (mode === "data") nextMode = "data";
    else if (mode === "schema") {
      if (SCHEMA_LITERALS.has(key)) continue;
      if (key !== "description" || typeof item !== "string") nextMode = "schema";
    } else if (SCHEMAS.has(key) || (key === "text" && isObject(item))) nextMode = "schema";
    else if (["args", "arguments", "variables", "documents"].includes(key)) nextMode = "data";
    else if (key === "input" && (name === "custom" || /(?:_call|tool_use)$/.test(value.type))) nextMode = "data";
    else if (key === "response" && (name === "functionResponse" || name === "function_response")) nextMode = "data";
    else if (key === "output" && /_call(?:_output)?$/.test(value.type)) nextMode = Array.isArray(item) ? "protocol" : "data";
    else if (["action", "operation"].includes(key) && /_call$/.test(value.type)) nextMode = "operation";
    else if (mode === "operation") {
      if (["type", "id", "name"].includes(key)) continue;
      nextMode = "data";
    } else if (key === "data" && name === "source" && value.type === "text") nextMode = "data";
    else if (TEXT_FIELDS.has(key)) {
      const signedText = key === "text" && (value.thought || value.thoughtSignature || value.thought_signature);
      if (signed && (key === "thinking" || key === "reasoning" || key === "reasoning_content" || signedText)) continue;
    } else if (!CONTAINERS.has(key) || typeof item === "string") continue;
    collectTextFields(item, path + "/" + escapePointer(key), fields, nextMode, key);
  }
}

function modelSpans(text, state) {
  if (state.model === "off" || state.unavailable) return [];
  state.checked = true;
  const spans = utils.astrlinkGuard(text);
  if (spans === null) {
    state.unavailable = true;
    if (state.model === "required") state.reject = "astrlink_unavailable";
    return [];
  }
  if (!Array.isArray(spans)) throw new Error("AstrLink Guard returned invalid spans");
  return spans;
}

const PRIORITY = { warn: 1, mask: 2, block: 3 };

function scanSegment(text, name, state) {
  if (!text || state.reject) return text;
  const spans = modelSpans(text, state);
  if (state.reject) return text;
  const candidates = new Map();
  function add(start, end, category, override) {
    if (start === end) return;
    if (!Number.isInteger(start) || !Number.isInteger(end) || start < 0 || end <= start || end > text.length) throw new Error("Invalid sensitive span");
    if (category !== "term" && state.allow.has(text.slice(start, end))) return;
    const action = override || state.actions.get(category) || "mask";
    const key = start + ":" + end + ":" + category;
    const previous = candidates.get(key);
    if (!previous || PRIORITY[action] > PRIORITY[previous.action]) candidates.set(key, { start, end, category, action });
  }
  function credential(key, value, start) {
    const category = API_NAME.test(key) ? "api_key" : PASSWORD_NAME.test(key) ? "password" : "";
    if (!state.enabled.has(category) || !value.trim()) return;
    const prefix = category === "api_key" && /^Bearer(?:[ \t]+|$)/i.exec(value);
    add(start + (prefix ? prefix[0].length : 0), start + value.length, category);
  }
  for (const rule of state.rules) {
    for (const match of text.matchAll(rule.regex)) {
      if (!match[0] || (rule.valid && !rule.valid(match[0]))) continue;
      const value = rule.capture ? match[1] : match[0];
      const start = match.index + (rule.capture ? match[0].lastIndexOf(value) : 0);
      add(start, start + value.length, rule.category, rule.action);
    }
  }
  credential(name, text, 0);
  if (state.enabled.has("api_key") || state.enabled.has("password")) {
    for (const match of text.matchAll(ASSIGNMENT)) {
      const value = match[2] ?? match[3] ?? match[4];
      credential(match[1], value, match.index + match[0].length + (match[4] === undefined ? 1 : 0));
    }
  }
  for (const span of spans) {
    if (state.labels.has(span.label)) add(span.start, span.end, span.label);
  }

  const masks = [];
  for (const candidate of candidates.values()) {
    const { category, action } = candidate;
    state.counts.set(category, (state.counts.get(category) || 0) + 1);
    if (action === "warn") state.warned = true;
    else if (state.isEgress || action === "block") state.reject = state.isEgress ? "redaction_residual" : "sensitive_content";
    else masks.push(candidate);
  }
  if (state.reject || masks.length === 0) return text;
  masks.sort((left, right) => left.start - right.start || right.end - left.end);
  const merged = [];
  for (const candidate of masks) {
    const previous = merged[merged.length - 1];
    if (previous && candidate.start < previous.end) previous.end = Math.max(previous.end, candidate.end);
    else merged.push(candidate);
  }
  const parts = [];
  let cursor = 0;
  for (const match of merged) {
    const marker = utils.placeholder(match.category.toUpperCase(), text.slice(match.start, match.end));
    parts.push(text.slice(cursor, match.start), marker);
    cursor = match.end;
  }
  parts.push(text.slice(cursor));
  return parts.join("");
}

function scanText(text, name, state) {
  const parts = [];
  let cursor = 0;
  for (const match of text.matchAll(MARKER)) {
    parts.push(scanSegment(text.slice(cursor, match.index), name, state), match[0]);
    cursor = match.index + match[0].length;
  }
  if (cursor === 0) return scanSegment(text, name, state);
  parts.push(scanSegment(text.slice(cursor), name, state));
  return parts.join("");
}

function inspect(text, name, state) {
  if (!/^\s*[[{]/.test(text) || API_NAME.test(name) || PASSWORD_NAME.test(name)) return scanText(text, name, state);
  try {
    JSON.parse(text);
  } catch {
    return scanText(text, name, state);
  }
  const tokenPattern = /("(?:[^"\\]|\\.)*")(\s*:)?/g;
  let key = "";
  return text.replace(tokenPattern, (token, quoted, colon) => {
    if (state.reject) return token;
    if (colon) {
      key = JSON.parse(quoted);
      return token;
    }
    const value = JSON.parse(quoted);
    const changed = scanText(value, key, state);
    key = "";
    return changed === value ? token : JSON.stringify(changed);
  });
}

function cleanNotice() {
  return { en: "Sensitive content was replaced locally before sending.", zh: "敏感内容已在本地替换后发送。" };
}

function unavailableNotice() {
  return { en: "AstrLink Guard is not installed; only configured rules were applied.", zh: "AstrLink Guard 尚未部署；本次仅应用已配置规则。" };
}

function warningNotice() {
  return { en: "A warning rule matched sensitive content. Other rules may also replace it.", zh: "敏感内容命中提醒策略，同时命中的其他规则仍可执行替换。" };
}

function processRequest(ctx, req, isEgress) {
  const config = ctx.config || {};
  const state = { ...policy(config), model: isEgress ? "off" : config.model || "required", isEgress, counts: new Map() };
  const fields = [];
  collectTextFields(req.body, "", fields);
  const ops = [];
  const effects = [];
  for (const field of fields) {
    const value = inspect(field.text, field.name, state);
    if (state.reject) break;
    if (value === field.text) continue;
    if (MEDIA_REF_IN_TEXT.test(value) || ops.length >= MAX_PATCH_OPS) {
      state.reject = "redaction_limit";
      break;
    }
    ops.push({ op: "replace", path: field.path, value });
  }
  if (ops.length > 0) effects.push({ type: "json.patch", ops });
  if (!state.checked && !state.reject) modelSpans("", state);
  for (const attachment of state.reject ? [] : utils.attachments()) {
    const reference = attachment.ref && attachment.ref.match(FILE_REF);
    const read = reference && attachment.kind === "document" ? utils.mediaText(attachment.ref) : null;
    if (config.strictAttachments && (!read || typeof read.text !== "string" || read.truncated)) {
      state.reject = "unreadable_attachment";
      break;
    }
    if (!read || typeof read.text !== "string") continue;
    const text = inspect(read.text, "", state);
    if (state.reject) break;
    if (text === read.text) continue;
    if (attachment.rewritable !== true || read.truncated) {
      state.reject = "sensitive_content";
      break;
    }
    if (effects.length >= MAX_EFFECTS) {
      state.reject = "redaction_limit";
      break;
    }
    effects.push({ type: "media.text", media: Number(reference[1]), text });
  }
  const findings = Array.from(state.counts, ([category, count]) => ({ rule: category, category, count }));
  if (state.reject) return { action: "reject", code: state.reject, findings };
  const result = { action: "continue", effects, findings };
  if (state.unavailable) result.notice = unavailableNotice();
  else if (state.warned) result.notice = warningNotice();
  else if (effects.length) result.notice = cleanNotice();
  return result;
}

export function ingress(ctx, req) {
  return processRequest(ctx, req, false);
}

export function egress(ctx, req) {
  return processRequest(ctx, req, true);
}

export function reply() {
  return { action: "pass" };
}
