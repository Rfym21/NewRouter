const DEFAULT_CATEGORIES = ["api_key", "password", "private_key", "email", "phone", "id_card", "bank_card", "ssn", "birthday", "serial", "mac", "passport", "iban"];
const CATEGORIES = [...DEFAULT_CATEGORIES, "ipv4", "ipv6", "home", "userhost", "bucket", "zh_name"];
const TITLES = [
  { en: "API keys and tokens", zh: "API 密钥和令牌" },
  { en: "Passwords and connection strings", zh: "密码与连接串" },
  { en: "Private keys", zh: "私钥" },
  { en: "Email addresses", zh: "邮箱地址" },
  { en: "Phone numbers", zh: "电话号码" },
  { en: "ID card numbers", zh: "身份证号" },
  { en: "Bank card numbers", zh: "银行卡号" },
  { en: "US Social Security numbers", zh: "美国社会保障号" },
  { en: "Labeled dates of birth", zh: "带提示词的出生日期" },
  { en: "Device serial numbers", zh: "设备序列号" },
  { en: "MAC addresses", zh: "MAC 地址" },
  { en: "Passport numbers", zh: "护照号码" },
  { en: "International bank account numbers (IBAN)", zh: "国际银行账户号码 (IBAN)" },
  { en: "IPv4 addresses", zh: "IPv4 地址" },
  { en: "IPv6 addresses", zh: "IPv6 地址" },
  { en: "Usernames in home directory paths", zh: "主目录路径中的用户名" },
  { en: "Hostnames and user@host pairs", zh: "主机名和用户@主机" },
  { en: "Cloud storage bucket names", zh: "云存储桶名称" },
  { en: "Chinese names with a title or role", zh: "带称谓或身份提示的中文姓名" },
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
  name: { en: "Magpie bidirectional reversible redaction", zh: "Magpie 双向可逆脱敏", "zh-TW": "Magpie 雙向可逆脫敏" },
  description: {
    en: "Uses local AstrLink Guard and rules to mask sensitive text and restore it in replies and tool calls. Optional local OCR covers sensitive image regions.",
    zh: "使用本地 AstrLink Guard 和规则替换敏感文本，在回复和工具调用中还原。可选用本地 OCR 遮盖图片中的敏感区域。",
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
      modelThreshold: {
        type: "number",
        title: { en: "Model confidence threshold", zh: "模型置信度阈值" },
        description: { en: "Lower values catch more candidates and can increase false positives", zh: "降低阈值可识别更多候选内容，也可能增加误报" },
        minimum: 0.5,
        maximum: 0.99,
        default: 0.8,
        visibleWhen: { model: ["required", "auto"] },
      },
      contextFilter: {
        type: "boolean",
        title: { en: "Filter false positives using context", zh: "按上下文过滤误报" },
        description: {
          en: "Skips common sample assignments and variable references. Also filters model candidates in code, logs, paths and common Chinese words.",
          zh: "跳过常见示例赋值和变量引用，并过滤代码、日志、路径和中文常用词中的模型误报。",
        },
        default: true,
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
        description: {
          en: "Select additional rules for network, identity and storage data. Chinese name cues supplement the model and can also run in rules-only mode.",
          zh: "可增选网络、证件、存储等规则。中文姓名提示默认辅助模型识别，勾选后在仅规则模式下也生效。",
        },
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
      sessionMemory: {
        type: "boolean",
        title: { en: "Remember sensitive values across turns", zh: "跨轮记忆敏感值" },
        description: {
          en: "Keeps original values in memory for recognition and restoration only with an explicit session ID, isolated by user, token and instance.",
          zh: "有明确会话标识时，在内存中保留原值供后续轮次识别和还原。按用户、令牌和插件实例隔离。",
        },
        default: false,
      },
      preserveKeyFormat: {
        type: "boolean",
        title: { en: "Preserve key format", zh: "保持密钥格式" },
        description: {
          en: "Uses a synthetic value with the same format for eligible keys. This reveals some structure, including length.",
          zh: "对符合条件的密钥生成同格式的虚构值。上游可见长度等部分结构信息。",
        },
        default: false,
      },
      imageOCR: {
        type: "boolean",
        title: { en: "Read images with PP-OCRv6", zh: "PP-OCRv6 图片脱敏" },
        description: {
          en: "Covers matching lines by default. Remote or unreadable images block the request.",
          zh: "本地识别内嵌图片，默认遮盖命中整行。远程或无法读取的图片会拦截请求。",
        },
        default: false,
      },
      imageMarkers: {
        type: "boolean",
        title: { en: "Replace image text with markers", zh: "图片局部替换并还原文字" },
        description: {
          en: "Draws markers for text replies. Uncertain word boundaries trigger whole-line masking. Small regions may only show a black bar. Original pixels cannot be restored.",
          zh: "绘制可在文字回复中还原的标记。词间边界不明确时遮盖整行，空间不足时只显示黑条。图片原像素无法恢复。",
        },
        visibleWhen: { imageOCR: [true] },
        default: false,
      },
      strictAttachments: {
        type: "boolean",
        title: { en: "Block unchecked attachments", zh: "拦截无法完整检查的附件" },
        description: {
          en: "Rejects unchecked images, remote files, unreadable and truncated documents. Sensitive text in a file that cannot be rewritten always blocks the request",
          zh: "拒绝未检查的图片、远程文件、不可读或被截断的文档。无法改写的文件命中替换规则时始终拦截",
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

function validIBAN(value) {
  const code = value.replace(/ /g, "").toUpperCase();
  let remainder = 0;
  for (const letter of code.slice(4) + code.slice(0, 4)) {
    const digit = parseInt(letter, 36);
    remainder = (remainder * (digit < 10 ? 10 : 100) + digit) % 97;
  }
  return remainder === 1;
}

function validIPv6(value) {
  if (value.includes(":::") || value === "::" || value === "::1") return false;
  const halves = value.split("::");
  const groups = value.split(":").filter(Boolean).length;
  if (halves.length === 1) return groups === 8 && !value.startsWith(":") && !value.endsWith(":");
  return halves.length === 2 && groups < 8 && !halves[0].startsWith(":") && !halves[1].endsWith(":");
}

const VERSION_CUE = /(?:\b(?:version|release|build|ver)|版本号?)\s*[:：=]?\s*v?$/i;
const PASSPORT_CUE = /(?:\bpassport(?:[ _-]*(?:no\.?|number|num|#))?|\breisepass(?:nummer)?|护照(?:号码?|编号)?|護照(?:號碼?|編號)?|パスポート(?:番号)?)\s*["']?\s*[:：=]?\s*(?:is\b|was\b|是|为|為|は)?\s*["']?$/i;
const MAC_CUE = /(?:\b(?:mac(?:[ _-]?(?:address|addr))?|hwaddr|ether|nic)|物理地址|网卡地址)\s*["']?\s*[:：=]?\s*["']?$/i;

function validSSN(value, before) {
  if (!/[- ]/.test(value) && !/(?:\bssn|\bsocial[ _-]?security(?:[ _-]?(?:number|no\.?))?|社保号|社会保障号)\s*["']?\s*[:：=#]?\s*["']?$/i.test(before))
    return false;
  const digits = value.replace(/[ -]/g, "");
  return !/^(?:000|666|9|\d{3}00|\d{5}0000|(\d)\1{8}$|123456789$|078051120$|219099999$)/.test(digits);
}

const BIRTH_CUE = /(?:\b(?:d\.?o\.?b\.?|birth[ _-]?(?:day|date)|date[ _-]?of[ _-]?birth|born(?:\s+on)?|geburtsdatum|geboren(?:\s+am)?)|生日|出生(?:日期|年月日|于|於)?|生年月日|誕生日)\s*["']?\s*[:：=]?\s*(?:is\b|was\b|为|為|是|は)?\s*["']?$/i;
const MONTHS = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"];
const MONTH_WORD = /(?:jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:t|tember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)\.?/i;
const DAY_WORD = /\d{1,2}(?:st|nd|rd|th)?/i;
const WORD_DATE = new RegExp(
  "\\b(?:" + MONTH_WORD.source + "[ \\t]+" + DAY_WORD.source + "|" + DAY_WORD.source + "[ \\t]+" + MONTH_WORD.source + "),?[ \\t]+(?:19|20)\\d{2}\\b",
  "gi",
);
const NUMERIC_DATE = /\b(?:(?:19|20)\d{2}(?:[-/.]\d{1,2}[-/.]\d{1,2}|[ \t]*年[ \t]*\d{1,2}[ \t]*月[ \t]*\d{1,2}[ \t]*日)|\d{1,2}[-/.]\d{1,2}[-/.](?:19|20)\d{2})(?!\w)/g;

function calendarDate(year, month, day) {
  const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  return day > 0 && day <= [0, 31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][month];
}

function validBirthday(value, before) {
  if (!BIRTH_CUE.test(before)) return false;
  const [first, middle, last] = value.match(/\d+/g).map(Number);
  if (last === undefined) {
    const month = MONTH_WORD.exec(value)[0].slice(0, 3).toLowerCase();
    return calendarDate(middle, MONTHS.indexOf(month) + 1, first);
  }
  if (first > 99) return calendarDate(first, middle, last);
  return calendarDate(last, first, middle) || calendarDate(last, middle, first);
}

function pathSecret(value, before, contextFilter) {
  if (!/[0-9]/.test(value) || !/[a-z]/i.test(value) || /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value)) return false;
  if (contextFilter && !/\/(?:tokens?|keys?|secrets?|hooks?|webhooks?|auth|reset)$/i.test(before)) {
    const words = value.split(/[-_]/);
    if (words.every((word) => /^(?:[a-z]+|v?\d{1,4})$/.test(word)) && words.filter((word) => /^[a-z]{2,}$/.test(word)).length >= 3) return false;
  }
  const frequencies = new Map();
  for (const letter of value) frequencies.set(letter, (frequencies.get(letter) || 0) + 1);
  let entropy = 0;
  for (const count of frequencies.values()) {
    const ratio = count / value.length;
    entropy -= ratio * Math.log2(ratio);
  }
  return entropy >= 3.5;
}

const BUILTINS = [
  { category: "private_key", regex: /-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----[\s\S]+?-----END (?:[A-Z0-9]+ )*PRIVATE KEY-----/g },
  {
    category: "api_key",
    regex:
      /\b(?:(?:sk-|gh[opsur]_|github_pat_|glpat-|hf_|gsk_|xai-|npm_|xox[abposr]-)[A-Za-z0-9_-]{16,}|(?:AKIA|ASIA)[A-Z0-9]{16}|AIza[\w-]{35}|eyJ[\w-]{6,}\.[\w-]{6,}\.[\w-]{6,})(?![\w-])/g,
  },
  { category: "api_key", regex: /\bBearer[ \t]+([A-Za-z0-9._~+/-]{8,}=*)/gi, capture: true },
  { category: "ssn", regex: /\b(?:\d{3}-\d{2}-\d{4}|\d{3} \d{2} \d{4}|\d{9})\b/g, valid: validSSN },
  { category: "birthday", regex: NUMERIC_DATE, valid: validBirthday },
  { category: "birthday", regex: WORD_DATE, valid: validBirthday },
  {
    category: "serial",
    regex: /\b[a-z0-9][a-z0-9-]{4,62}[a-z0-9]\b/gi,
    valid: (value, before) =>
      /\d/.test(value) && /(?:\bserial(?:[ _-]?(?:number|no\.?|num))?|\bs\/n|\bsn|序列号|序列號|序號)\s*["']?\s*[:：=#]?\s*["']?$/i.test(before),
  },
  { category: "password", regex: /\b[a-z][a-z0-9+.-]*:\/\/[^\s:@/]*:([^\s/@]+)@/gi, capture: true },
  {
    category: "email",
    regex: /\b[\w.%+-]{1,64}@[a-z0-9-]{1,63}(?:\.[a-z0-9-]{1,63}){0,8}\.[a-z]{2,24}\b(?!\.\w)/gi,
    valid: (value) => !/@[\w-]+\.(?:png|jpe?g|gif|webp|svg)$/i.test(value),
  },
  { category: "id_card", regex: /\b[1-8]\d{5}(?:18|19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx]\b/g, valid: validId },
  { category: "bank_card", regex: /\b[2-6]\d{12,18}\b|\b[2-6]\d{3}(?:[ -]\d{4}){3}(?:[ -]\d{1,3})?\b/g, valid: validCard },
  {
    category: "phone",
    regex: /(?<![\w+])\+[1-9]\d{0,2}(?:[ -]?\(\d{2,4}\))?(?:[ -]?\d){5,14}\b|(?<!\w)\(\d{2,4}\)[ -]?\d{3,4}[ -]?\d{4}\b|\b0\d{2,3}-\d{7,8}\b|(?<![a-zA-Z0-9])(?:86[ -]?)?1[3-9]\d(?:[ -]?\d{4}){2}\b/g,
    valid: (value) => /^\d{8,15}$/.test(value.replace(/\D/g, "")),
  },
  {
    category: "phone",
    regex: /\b(?:(?:00|011)[ -]?\d{1,3}[ -])?\d{2,4}[ -]\d{3,4}[ -]\d{3,4}\b/g,
    valid: (value, before) => PHONE_CUE.test(before),
  },
  {
    category: "ipv4",
    regex: /(?<![\w.])(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(?!\w|\.\d)/g,
    valid: (value, before) => !/^(?:0|127)\./.test(value) && !VERSION_CUE.test(before),
  },
  {
    category: "ipv6",
    regex: /(?<![\w:])[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,8}(?![\w:]|\.\d)/gi,
    valid: validIPv6,
  },
  {
    category: "mac",
    regex: /(?<![\w:.-])(?:[0-9a-f]{2}(?::[0-9a-f]{2}){5}|[0-9a-f]{2}(?:-[0-9a-f]{2}){5}|[0-9a-f]{4}(?:\.[0-9a-f]{4}){2})(?![\w:-]|\.\w)/gi,
  },
  {
    category: "passport",
    regex: /\b[a-z0-9]{6,10}\b/gi,
    valid: (value, before) => PASSPORT_CUE.test(before) && value.replace(/\D/g, "").length >= 5 && !/^(\d)\1+$/.test(value),
  },
  {
    category: "iban",
    regex: /\b[A-Z]{2}\d{2}(?:[a-z0-9]{11,30}|(?: [a-z0-9]{4}){2,7}(?: [a-z0-9]{1,4})?)\b/gi,
    valid: validIBAN,
  },
  {
    category: "home",
    regex: /(?:\/(?:home|Users)\/|\b[a-z]:[\\/]Users[\\/])([\w.\-\u3400-\u9fff]{1,64})(?![\w.\-\u3400-\u9fff])/gi,
    capture: true,
    valid: (value) => !/^(?:\.{1,2}|public|shared|default)$/i.test(value),
  },
  {
    category: "userhost",
    regex: /(?:\b(?:hostname|host_name|computername)|主机名|主機名)\s*[:：=]\s*["']?([\w-]+(?:\.[\w-]+)*)/gi,
    capture: true,
  },
  {
    category: "userhost",
    regex: /(?:\b(?:ssh|scp|sftp|rsync)(?:\s+[^@\n]{0,60}?\s+|\s+|:\/\/)|^|\s)([\w.-]+@[\w-]+(?:\.[\w-]+)*)(?![\w-])/gi,
    capture: true,
    valid: (value, before) => !value.split("@")[1].includes(".") || /\b(?:ssh|scp|sftp|rsync)\b[^@\n]*$/i.test(before),
  },
  {
    category: "bucket",
    regex: /\b(?:s3a?|gs|oss|cos|obs|r2|tos):\/\/([a-z0-9][a-z0-9.-]{1,61}[a-z0-9])(?![\w.-])/gi,
    capture: true,
  },
  {
    category: "bucket",
    regex: /\b([a-z0-9][a-z0-9.-]{1,61}[a-z0-9])\.(?:s3(?:[.-][a-z0-9-]+)?\.amazonaws\.com|oss-[a-z0-9-]+\.aliyuncs\.com|storage\.googleapis\.com)\b/gi,
    capture: true,
  },
];
const API_NAME = /(?:^|[_.-])(?:api[_-]?key|access[_-]?key(?:[_-]?id)?|(?:auth|access|refresh|session)?[_-]?token|authorization)$/i;
const PASSWORD_NAME = /(?:^|[_.-])(?:password|passwd|pwd|secret|secret[_-]?key|client[_-]?secret|secret[_-]?access[_-]?key)$/i;
const ASSIGNMENT = /\b([a-z][a-z0-9_.-]*)["']?[ \t]*(?::=?|=)\s*/gi;
const ASSIGNED_VALUE = /^(?:"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)'|((?:\$\{[^}\n]+\}|\[[ \t]*["']\w+["'][ \t]*\]|\([^()\r\n]{0,384}\)|[^\s"'`,;{}\]])+))/;
const SAMPLE_VALUE =
  /^(?:<?(?:your[-_])?(?:api[-_]?key|access[-_]?token|token|secret|password)(?:[-_]here)?>?|(?:example|sample|dummy|placeholder)[-_](?:api[-_]?key|token|secret))$/i;
const VARIABLE =
  /^(?:\$\{[a-z_]\w*\}|\$[a-z_]\w*|(?:process\.env|[i]mport\.meta\.env)\.[a-z_]\w*|(?:os\.getenv|System\.getenv)\(["']\w+["']\)|(?:os\.environ|process\.env|[i]mport\.meta\.env)\[[ \t]*["'][a-z_]\w*["'][ \t]*\])$/i;
const EXPRESSION =
  /^(?:null|undefined|none|true|false|[a-z_$][\w$]*(?:\.[a-z_$][\w$]*)*\(\)|[a-z_$][\w$]*(?:\.[a-z_$][\w$]*)*\?\.[a-z_$][\w$]*(?:\??\.[a-z_$][\w$]*)*)$/i;
const CALL_WITH_ARGUMENTS = /^[a-z_$][\w$.]*\([ \t]*[a-z_$][\w$.]*(?:[ \t]*,[ \t]*[a-z_$][\w$.]*)*[ \t]*\)$/i;
const DECLARATION = /\b(?:const|let|var)[ \t]+$/;
const TYPE_DECLARATION = /\b(?:type|interface)\s+\w+[^{}]*\{[^}]*$/;
const TYPE_NAME = /^(?:string|boolean|number|unknown|any)$/;
const ISO_TIMESTAMP = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})?$/i;
const METADATA_DATE = /(?:\b|_)(?:published|released|updated|modified|expires?|expiry)(?:[ _-](?:on|at))?["']?\s*[:=]?\s*["']?[\d./-]*$/i;

function nextAssignment(value) {
  const key = /^(--)?([a-z_][\w.-]*)=(?!=)/i.exec(value);
  if (!key) return false;
  const name = key[2];
  return key[1] || API_NAME.test(name) || PASSWORD_NAME.test(name) || /^[A-Z][A-Z0-9]*_[A-Z0-9_]+$/.test(name) || /^(?:bind|addr|listen|host|port)(?:_addr)?$/i.test(name);
}

function assignmentReference(text, match, value, start) {
  if (VARIABLE.test(value) || EXPRESSION.test(value)) return true;
  if (/\s$/.test(match[0]) && nextAssignment(value)) return true;
  const prefix = text.slice(Math.max(0, match.index - 96), match.index);
  const statement = text[start + value.length] === ";";
  if (/^=\d+\.\d+/.test(value) && /\bpip\d*\s+install\s+/i.test(prefix)) return true;
  if (statement && /^hashPassword\d+$/.test(value)) return true;
  if (/\w+\(\s*$/.test(prefix) && /^token_v\d+\)$/.test(value)) return true;
  if (match[0].trimEnd().endsWith(":")) {
    if (value === "~" || (value === "#" && /:\s+$/.test(match[0]))) return true;
    if (TYPE_NAME.test(value) && (DECLARATION.test(prefix) || TYPE_DECLARATION.test(prefix))) return true;
    if (match[0].includes("\n") && /^[\w.-]+:$/.test(value)) return true;
  }
  if (/^(?:env\.[A-Z_][A-Z0-9_]*|(?:request|req)\.headers\.authorization)$/.test(value)) return true;
  if (/^(?:get|load|read|refresh|generate)_(?:access_|auth_|refresh_)?token(?:_v\d+)?$/.test(value)) return true;
  if (!CALL_WITH_ARGUMENTS.test(value)) return false;
  return match[0].includes(":=") || DECLARATION.test(prefix) || (statement && /^(?:get|read|load|create|fetch|refresh)[A-Z_]/.test(value));
}

const MARKER = /\{\{NR_[A-Z][A-Z0-9_]{0,23}_[0-9a-f]{16}\}\}/g;

const SURNAME =
  "(?:欧阳|司马|诸葛|上官|夏侯|慕容|皇甫|公孙|司徒|令狐|[王李张刘陈杨黄赵吴周徐孙马朱胡郭何林高罗郑梁谢宋唐许韩冯邓曹彭曾肖田董袁潘于蒋蔡余杜叶程苏魏吕丁任沈姚卢姜崔钟谭陆汪范金石廖贾夏韦付方白邹孟熊秦邱江尹段雷侯龙史陶顾毛郝龚邵万钱严孔汤常温康施文牛齐易乔庄章宁梅傅尉邢颜黎薛柳])";
const CHINESE_NAME = SURNAME + "[\\u3400-\\u9fff]{1,2}?";
const TITLE = "(?:先生|女士|老师|同学|医生|经理|主任|总监|小姐)";
const ROLE = "(?:姓名|联系人|客户|收件人|负责人|经办人|申请人|患者|发件人|收货人|同事|我叫|名叫|名字|审核人|作者|签收人)(?:是|为|叫)?[ \\t:：=]*";
const NAME_CUES = [
  new RegExp(ROLE + "(" + CHINESE_NAME + ")(?=$|[^\\u3400-\\u9fff]|" + TITLE + "|[在要和的将于说住已请来会])", "g"),
  new RegExp("(" + CHINESE_NAME + ")(?=" + TITLE + ")", "g"),
  new RegExp("(?:给|通知|联系|让|请|抄送)(" + CHINESE_NAME + ")(?=发|写|回|打|说|寄|转|确认|处理|签收)", "g"),
  /(?:昵称|暱稱|叫我|叫他|叫她)[ \t:：=]*([阿小][\u3400-\u9fff])(?=$|[^\u3400-\u9fff])/g,
  /(?:让|请|跟|找|通知|联系|转告|给)([阿小][\u3400-\u9fff])(?=带上|核对|确认|处理|签收|回电|发来|发消息|联系|安排|参加)/g,
];
const COMMON_NICKNAME_WORD = /^(?:小组|小区|小队|小号|小事|小时|小心|小班|小店|小车|小型|小米|阿里)$/;
const NAME_WITH_TITLE = new RegExp("^(" + CHINESE_NAME + ")(?=" + TITLE + "|[，。！？、])");
const ORDINARY_WORD =
  /^(?:白名单|用户名|关键词|关键字|文档|文件|文字|文本|文案|文法|方法|方案|版本|程序|应用|系统|函数|语言|模型|接口|链接|项目|代码|管理|日志|字段|路径|路由|查询|参数|时间|星期[一二三四五六日]|周[末一二三四五六日]|产品|公司|服务|名称|信息|配置|输出|请求|张量|方向|安全|成功|验证|结果|大小|颜色|图像|常量|变量|数据|生成|搜索|开发|测试|工程|任务|用户|安装|邮件|地址|号码)$/;
const LOG_FIELD =
  /(?:\b(?:trace|span|request|response|session|event|job|task|run|build|call|message|correlation|log|commit|thread|process)(?:[_.-]?id)?|\bid|\b(?:sha(?:1|256|512)|md5|digest|hash|uuid|timestamp|etag|checksum))$/i;
const TECHNICAL_NAME =
  /^(?:OpenAI|Claude|Codex|GPT|Gemini|Anthropic|ChatGPT|GitHub|NewRouter|Magpie|Docker|JavaScript|Python|Linux|Windows|Node|TypeScript|JSON|HTTP)$/i;
const CODE_ID = /^(?:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|(?:req|msg|resp|toolu|call|chatcmpl|thread|turn|task|trace|evt)[_-][\w-]+)$/i;
const SECRET_CUE = /(?:\b(?:api[_-]?key|token|secret|passw(?:or)?d|pin|bearer)|密码|口令|密钥|令牌)\s*(?:is|是|为|[:：=])?\s*["']?$/i;

const PHONE_CUE = /(?:\b(?:phone|telephone|mobile|tel|office|call|dial|ring|my number|whatsapp)|电话|手機|手机|携帯|電話|전화|联系|请打)(?:[ _-]?(?:number|no\.?))?["']?\s*(?:[:：=]|is|是)?\s*["']?$/i;
const BUSINESS_ID = /(?:\b(?:order|invoice|task|ticket|build|trace|request|req|job|session|item|product|event|record|inode|nonce)(?:[_.-]?(?:id|no|number))?|\buser[_.-]?id|\bid|订单号?|编号|流水号|工单号|批次号|单号)["']?\s*[:：=是>为_-]?\s*#?\s*["']?$/i;
const MEASURE = /^\s*(?:(?:tokens?|[numμ]?s|bytes?|[kmg]i?b)\b|%|条|纳秒|毫秒|字节)/i;

function technicalNumber(value, before, after) {
  if (/^\d+$/.test(value) && (/\d$/.test(before) || /^\d/.test(after))) {
    const leading = before.match(/\d*$/)[0];
    const trailing = after.match(/^\d*/)[0];
    value = leading + value + trailing;
    before = before.slice(0, before.length - leading.length);
    after = after.slice(trailing.length);
  }
  if (PHONE_CUE.test(before) || !/^\+?\d{8,15}$/.test(value)) return false;
  if (BUSINESS_ID.test(before) || MEASURE.test(after)) return true;
  if (/\b(?:duration|elapsed|latency|timeout)[_.-]?(?:ms|ns|us|seconds)["']?\s*[:=]?\s*["']?$/i.test(before)) return true;
  if (/(?:[#￥¥$€£]|\b(?:USD|EUR|CNY|RMB))\s*$/i.test(before) || /\d\.$/.test(before) || /^\.\d/.test(after)) return true;
  return /\/(?:users|items|orders|tasks|issues|products)\/$/i.test(before) || (before.endsWith("/") && /^\.html?\b/.test(after));
}

function technicalContact(value, label, before, after) {
  if (label === "mac") return /^(?:[f:.-]+|[0:.-]+)$/i.test(value) || (!/[a-f]/i.test(value) && !MAC_CUE.test(before));
  if (label === "phone" || label === "account") return technicalNumber(value, before, after);
  if (label === "home") return /\/api\/(?:v\d+\/)?users\/$/i.test(before) && /^\d+$/.test(value);
  if (label !== "email" && label !== "userhost") return false;
  if (/^git@/i.test(value) && (/^:[\w.-]+\//.test(after) || /\bssh\s+(?:-\w+\s+)*$/i.test(before))) return true;
  if (label === "userhost") {
    if (/@v?\d+\.\d+\.\d+(?:-[\w.-]+)?$/i.test(value) || /@\d+x$/i.test(value)) return true;
    return /@v?\d+$/i.test(value) && !/\b(?:ssh|scp|sftp|rsync)\b[^@\n]*$/i.test(before);
  }
  if (/@\d+(?:\.\d+)?x\.(?:zip|mov|mp4|png|jpe?g|gif|webp|svg|avif|pdf)$/i.test(value)) return true;
  if (/@(?:[\w-]+\.(?:pdf|json|avif|heic|png|jpe?g|gif|webp|svg)|(?:agents|readme|claude)\.md)$/i.test(value)) return true;
  if (/@(?:pytest\.(?:fixture|mark\.\w+)|dataclasses\.dataclass|functools\.(?:cache|lru_cache))$/.test(value)) return true;
  if (/^\.\w/.test(after)) return true;
  if (/@users\.noreply\.github\.com$/i.test(value) && /\b(?:Author|Committer|Co-authored-by):[^\n]*<$/i.test(before)) return true;
  if (/@example\.(?:com|net|org)$/i.test(value) && /(?:\be\.g\.|\bexample:|示例[:：])[^\n]{0,32}$/i.test(before)) return true;
  if (/[a-z][\w+.-]*:\/\/[^/?#\s@]*:[^/?#\s@]*$/i.test(before)) return true;
  return /\b(?:https?|git|ssh|sftp):\/\/$/i.test(before) && /^[a-z][a-z._-]{0,30}@/i.test(value);
}

function codeReference(value, before, after) {
  if (/^\w+\.\w+(?:\.\w+)*$/.test(value) && VARIABLE.test(value)) return true;
  const left = before.match(/[\w@./:-]*$/)[0];
  const right = after.match(/^[\w@./:-]*/)[0];
  const token = left + value + right;
  if (/\.(?:go|rs|jsx?|tsx?|py|java|cc|cpp|rb):[\w.-]+$/.test(token)) return true;
  if (/\/(?:skills\/)?[\w-]+:[\w-]+$/.test(token) && !token.includes("://")) return true;
  if (/\/\.ssh\/id_(?:ed25519|ecdsa|rsa)(?:_\d+)?(?:\.pub)?$/.test(token)) return true;
  if (/\bfrom\s+["']$/.test(before) && /^[\w@./-]+$/.test(value) && /^["']/.test(after)) return true;
  if (/\bgo (?:get|install)\s+/.test(before) && /^[\w./-]+@v\d+\.\d+\.\d+/.test(token)) return true;
  if (/^[\w.-]+==\d+\.\d+/.test(value + after)) return true;
  if (/^\w+\d+\w*$/.test(value) && /^\w*\(/.test(after) && /:=\w*$/.test(before)) return true;
  if (/^token_v\d+$/.test(value) && /^\)/.test(after)) return true;
  if (/^hashPassword\d+$/.test(value) && /^;/.test(after)) return true;
  return /^(?:access|auth|refresh)_token_v\d+$/.test(value) && /\b(?:const|let|var)\s+\w+\s*=\s*["']$/.test(before);
}

function likelyTechnical(value, label, name, before, after) {
  if (technicalContact(value, label, before || name, after)) return true;
  if (label === "email") return !/@[^\s@]+\.[a-z]{2,24}$/i.test(value);
  if (label === "url" || label === "ip_address" || label === "payment_card") return false;
  if (label === "common_secret" && codeReference(value, before, after)) return true;
  if (label === "common_secret" && PASSPORT_CUE.test(before || name) && /^(?:config|schema|version|enabled|disabled)\d?$/i.test(value)) return true;
  if (label === "private_address" && /\bpids?\s*[:=][\d, \t]*$/i.test(before) && /^[\d, \t]+$/.test(value)) return true;
  if (label === "private_date") {
    const timestamp = before.match(/[\dT:+.-]*$/i)[0] + value + after.match(/^[\dTZ:+.-]*/i)[0];
    if (ISO_TIMESTAMP.test(timestamp)) return true;
    if (/^(?:on|in|at|was|is)$/i.test(value)) return true;
    if (/\b(?:last|next|this)\s+$/i.test(before) && /^(?:day|week|month|year)$/i.test(value)) return true;
    if (METADATA_DATE.test(before || name) && /^[\dTZ:+./-]+$/i.test(value)) return true;
  }
  if (label === "account" && /^@v?\d+\.\d+\.\d+-[\w.-]+/.test(after)) return true;
  if (API_NAME.test(name) || PASSWORD_NAME.test(name) || SECRET_CUE.test(before)) return false;
  if (label === "account" && /^v$/i.test(value) && /^\d/.test(after)) return true;
  if (label === "account" && /\b(?:Author|Committer|Co-authored-by):\s*$/i.test(before) && /^\s*<[^<>\s]+@users\.noreply\.github\.com>/i.test(after)) return true;
  if (/^[\w.-]+@v?\d+(?:\.\d+)*$/.test(value) && /\b(?:npm|pnpm|yarn|bun)\s+(?:add|install|i|remove)\s+[^\n]*$/i.test(before)) return true;
  if (/^\d+$/.test(value) && /^\s*(?:tokens?|ms|bytes?|KiB|MiB|GiB)\b/i.test(after)) return true;
  if (/^(?:BV1[A-Za-z0-9]{9}|av\d{5,12}|0x[a-f\d]{4,16})$/i.test(value)) return true;
  const key = before.match(/([\w.-]+)["']?\s*[:=]\s*["']?$/)?.[1];
  if (LOG_FIELD.test(name) || LOG_FIELD.test(key || "") || LOG_FIELD.test(before.trimEnd()) || CODE_ID.test(value)) return true;
  if (/^(?:0x)?(?:[0-9a-f]{32}|[0-9a-f]{40}|[0-9a-f]{64}|[0-9a-f]{128})$/i.test(value) || VERSION_CUE.test(before)) return true;
  if (/^v?\d+\.\d+\.\d+(?:[.-][\w.-]+)?$/i.test(value)) return true;
  if (label === "private_date") return /\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}/.test(value + after.slice(0, 6));
  if (label === "phone" || label === "account") return /^\d+$/.test(value) && /^x\d+/.test(after);
  if (/^(?:[a-z]:[\\/]|(?:\.\.?|~)?\/)[^\n]+$/i.test(value) || /^(?:[\w-]+[./\\])+[\w-]+\.(?:go|ts|tsx|js|json|py|rs|css|md|log)$/i.test(value)) return true;
  if (/^[a-z_$][\w.$]*$/i.test(value) && (after.startsWith("(") || /\b(?:const|class|func|function|let|var|type|[i]mport|package)\s+$/.test(before)))
    return true;
  if (label === "private_address") return /^[\w.-]+(?:[\\/][\w.-]+)+$/.test(value);
  if (label !== "private_person") return false;
  if (/^(?:he|she|they|we|i)$/i.test(value) && /^\s+(?:was|were|is|are|am)\b/i.test(after)) return true;
  if (value.length < 2 || /[\d/_@\\]/.test(value) || /[\\/]$/.test(before) || /^[\\/]/.test(after)) return true;
  if (TECHNICAL_NAME.test(value) || COMMON_NICKNAME_WORD.test(value)) return true;
  if (/\b(?:Claude|Codex|Gemini)\b/.test(before) && /^(?:Opus|Sonnet|Haiku)\b/i.test(before.match(/\w*$/)[0] + value + after)) return true;
  if (/^(?:Dr|Prof|Mr|Mrs|Ms)\.$/i.test(value) && /^[ \t]+[A-Z]/.test(after)) return true;
  return ORDINARY_WORD.test(value) || /[a-z][A-Z][a-z]/.test(value) || /^\w+\.(?:js|go|py|ts|json|log|txt)$/i.test(value);
}

function birthdayBounds(text, name, start, end) {
  const base = Math.max(0, start - 32);
  const window = text.slice(base, start + 40);
  for (const pattern of [NUMERIC_DATE, WORD_DATE]) {
    for (const match of window.matchAll(pattern)) {
      const left = base + match.index;
      const right = left + match[0].length;
      if (start < left || start >= right) continue;
      const before = left === 0 ? name : text.slice(Math.max(0, left - 80), left);
      if (!BIRTH_CUE.test(before)) continue;
      if (end <= right && !validBirthday(match[0], before)) return null;
      if (end > right && /^[,，.。;；!?！？]/.test(text.slice(right, end)) && !/\d/.test(text.slice(right, end))) return { start, end: right };
    }
  }
  return { start, end };
}

function modelCandidate(text, name, span, state) {
  const { start, end, label } = span;
  const raw = text.slice(start, end);
  const value = raw.trim();
  if (!value) return null;
  const offset = start + raw.indexOf(value);
  const finish = offset + value.length;
  if (state.contextFilter && likelyTechnical(value, label, name, text.slice(Math.max(0, offset - 128), offset), text.slice(finish, finish + 96))) {
    utils.filtered(label);
    return null;
  }
  if (label === "private_date" && state.contextFilter) {
    const bounds = birthdayBounds(text, name, offset, finish);
    if (!bounds) utils.filtered(label);
    return bounds;
  }
  const clipped = label === "private_person" && NAME_WITH_TITLE.exec(value);
  return { start: offset, end: clipped ? offset + clipped[1].length : finish };
}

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
  return {
    rules,
    actions,
    enabled,
    allow: new Set(config.allow || []),
    labels: new Set(config.modelCategories || DEFAULT_MODEL_CATEGORIES),
    threshold: config.modelThreshold ?? 0.8,
    contextFilter: config.contextFilter !== false,
    sessionMemory: config.sessionMemory === true,
  };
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

function detectBatch(fields, state) {
  if (state.model === "off") return;
  state.collecting = true;
  for (const field of fields) {
    inspect(field.text, field.name, state);
    if (state.reject) return;
  }
  state.collecting = false;
  const texts = state.detections.size ? Array.from(state.detections.keys()) : [""];
  const batch = utils.astrlinkGuardBatch(texts);
  if (batch === null) {
    state.unavailable = true;
    if (state.model === "required") state.reject = "astrlink_unavailable";
    return;
  }
  if (!Array.isArray(batch) || batch.length !== texts.length) throw new Error("AstrLink Guard returned an invalid batch");
  for (let index = 0; index < texts.length; index++) {
    if (!Array.isArray(batch[index])) throw new Error("AstrLink Guard returned invalid spans");
    state.detections.set(texts[index], batch[index]);
  }
}

const PRIORITY = { warn: 1, mask: 2, block: 3 };
const EMAIL_ATTACHMENT = /\.(?:png|jpe?g|gif|webp|svg|heic|avif|json|txt|md|zip|pdf|tar\.gz)$/i;

function scanSegment(text, name, state) {
  if (!text || state.reject) return text;
  if (state.collecting) {
    state.detections.set(text, []);
    if (state.detections.size > 4096) state.reject = "redaction_limit";
    return text;
  }
  const candidates = new Map();
  function add(start, end, category, override) {
    if (start === end) return;
    if (!Number.isInteger(start) || !Number.isInteger(end) || start < 0 || end <= start || end > text.length) throw new Error("Invalid sensitive span");
    if (state.contextFilter && category === "email" && /[\\/]$/.test(text.slice(Math.max(0, start - 1), start))) {
      const value = text.slice(start, end);
      const suffix = EMAIL_ATTACHMENT.exec(value);
      if (suffix && /@[^@]+\.[a-z]{2,24}$/i.test(value.slice(0, suffix.index))) end = start + suffix.index;
    }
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
      if (!match[0]) continue;
      const value = rule.capture ? match[1] : match[0];
      const start = match.index + (rule.capture ? match[0].lastIndexOf(value) : 0);
      const before = start === 0 ? name : text.slice(Math.max(0, start - 128), start);
      if (rule.valid && !rule.valid(value, before)) continue;
      if (state.contextFilter && technicalContact(value, rule.category, before, text.slice(start + value.length, start + value.length + 64))) continue;
      add(start, start + value.length, rule.category, rule.action);
    }
  }
  credential(name, text, 0);
  if (state.enabled.has("api_key")) {
    for (const url of text.matchAll(/\bhttps?:\/\/[^\s/?#"'<>]+\/[^\s?#"'<>]*/gi)) {
      const path = url[0].indexOf("/", url[0].indexOf("://") + 3);
      for (const part of url[0].slice(path).matchAll(/\/([\w-]{20,256})(?=\/|$)/g)) {
        const start = url.index + path + part.index + 1;
        if (pathSecret(part[1], text.slice(Math.max(url.index, start - 17), start - 1), state.contextFilter)) add(start, start + part[1].length, "api_key");
      }
    }
  }
  if (state.enabled.has("api_key") || state.enabled.has("password")) {
    for (const match of text.matchAll(ASSIGNMENT)) {
      if (!API_NAME.test(match[1]) && !PASSWORD_NAME.test(match[1])) continue;
      let start = match.index + match[0].length;
      if (match[0].trimEnd().endsWith(":") && DECLARATION.test(text.slice(Math.max(0, match.index - 32), match.index))) {
        const annotation = /^(\w+)[ \t]*=[ \t]*/.exec(text.slice(start));
        if (annotation && TYPE_NAME.test(annotation[1])) start += annotation[0].length;
      }
      if (/[?&]/.test(text[match.index - 1]) && match[0].endsWith("=") && !/["']/.test(text[start])) {
        const parameter = /^[^\s&#"'`<>]+/.exec(text.slice(start));
        if (parameter) credential(match[1], parameter[0], start);
        continue;
      }
      const assigned = ASSIGNED_VALUE.exec(text.slice(start));
      if (!assigned) continue;
      const value = assigned[1] ?? assigned[2] ?? assigned[3];
      const quoted = assigned[3] === undefined;
      if (state.contextFilter && (SAMPLE_VALUE.test(value) || ISO_TIMESTAMP.test(value) || (!quoted && assignmentReference(text, match, value, start)))) continue;
      credential(match[1], value, start + (quoted ? 1 : 0));
    }
  }
  const byModel = state.model !== "off" && !state.unavailable;
  if (byModel && state.labels.has("private_person")) {
    for (const match of text.matchAll(/\b[Cc]all me ([A-Z][a-z]{1,24})(?= for short\b)/g)) {
      const end = match.index + match[0].length;
      if (!TECHNICAL_NAME.test(match[1])) add(end - match[1].length, end, "private_person");
    }
  }
  if (state.enabled.has("zh_name") || (byModel && state.labels.has("private_person"))) {
    const category = state.enabled.has("zh_name") ? "zh_name" : "private_person";
    for (const cue of NAME_CUES) {
      for (const match of text.matchAll(cue)) {
        const value = match[1];
        if (ORDINARY_WORD.test(value) || COMMON_NICKNAME_WORD.test(value)) continue;
        const start = match.index + match[0].length - value.length;
        add(start, start + value.length, category);
      }
    }
  }
  if (state.sessionMemory && !state.isEgress) {
    for (const span of utils.knownSpans(text)) {
      if (state.enabled.has(span.label) || (byModel && state.labels.has(span.label)) || span.label === "term" || span.label === "custom") {
        add(span.start, span.end, span.label, span.label === "custom" ? "mask" : undefined);
      }
    }
  }
  for (const span of state.detections.get(text) || []) {
    if (!state.labels.has(span.label) || span.score < state.threshold) continue;
    const candidate = modelCandidate(text, name, span, state);
    if (candidate) add(candidate.start, candidate.end, span.label);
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
  if (state.imageLine) {
    state.imageLine.matched = true;
    if (!state.imageMarkers || state.imageLine.text !== text) return text;
  }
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
    const marker = utils.placeholder(match.category.toUpperCase(), text.slice(match.start, match.end), state.imageLine ? "image" : undefined);
    if (state.imageLine) {
      utils.imageSpan(state.imageLine.image, state.imageLine.line, match.start, match.end, marker);
      continue;
    }
    parts.push(text.slice(cursor, match.start), marker);
    cursor = match.end;
  }
  parts.push(text.slice(cursor));
  return parts.join("");
}

function scanText(text, name, state) {
  const protectedRanges = utils.protectedSpans(text);
  for (const match of text.matchAll(MARKER)) protectedRanges.push({ start: match.index, end: match.index + match[0].length });
  if (protectedRanges.length === 0) return scanSegment(text, name, state);
  protectedRanges.sort((left, right) => left.start - right.start);
  const parts = [];
  let cursor = 0;
  for (const { start, end } of protectedRanges) {
    if (start < cursor) continue;
    parts.push(scanSegment(text.slice(cursor, start), name, state), text.slice(start, end));
    cursor = end;
  }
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

function collectMedia(config, state, fields) {
  for (const attachment of utils.attachments()) {
    const reference = attachment.ref && attachment.ref.match(FILE_REF);
    if (attachment.kind === "image" && config.imageOCR) {
      if (!reference) return "unreadable_attachment";
      if (state.isEgress) continue;
      const media = Number(reference[1]);
      const lines = utils.ocrLines(media);
      if (!Array.isArray(lines)) return "unreadable_attachment";
      for (let index = 0; index < lines.length; index++) fields.push({ name: "", text: lines[index], image: media, line: index });
      continue;
    }
    const read = reference && attachment.kind === "document" ? utils.mediaText(attachment.ref) : null;
    if (config.strictAttachments && (!read || typeof read.text !== "string" || read.truncated)) return "unreadable_attachment";
    if (read && typeof read.text === "string") {
      fields.push({ name: "", text: read.text, document: Number(reference[1]), rewritable: attachment.rewritable === true && !read.truncated });
    }
  }
}

function processRequest(ctx, req, isEgress) {
  const config = ctx.config || {};
  const state = {
    ...policy(config),
    model: isEgress ? "off" : config.model || "required",
    imageMarkers: config.imageMarkers,
    isEgress,
    counts: new Map(),
    detections: new Map(),
  };
  const fields = [];
  collectTextFields(req.body, "", fields);
  state.reject = collectMedia(config, state, fields);
  if (!state.reject) detectBatch(fields, state);
  const ops = [];
  const effects = [];
  const covers = new Map();
  for (const field of fields) {
    if (state.reject) break;
    state.imageLine = field.image !== undefined ? field : null;
    const value = inspect(field.text, field.name, state);
    if (field.matched) {
      if (!covers.has(field.image)) covers.set(field.image, []);
      covers.get(field.image).push(field.line);
    }
    if (value === field.text) continue;
    if (field.document !== undefined) {
      if (!field.rewritable) {
        state.reject = "sensitive_content";
        break;
      }
      effects.push({ type: "media.text", media: field.document, text: value });
      continue;
    }
    if (MEDIA_REF_IN_TEXT.test(value) || ops.length >= MAX_PATCH_OPS) {
      state.reject = "redaction_limit";
      break;
    }
    ops.push({ op: "replace", path: field.path, value });
  }
  if (ops.length > 0) effects.push({ type: "json.patch", ops });
  if (effects.length > MAX_EFFECTS) state.reject = "redaction_limit";
  const findings = Array.from(state.counts, ([category, count]) => ({ rule: category, category, count }));
  if (state.reject) return { action: "reject", code: state.reject, findings };
  for (const [media, lines] of covers) utils.coverLines(media, lines);
  const result = { action: "continue", effects, findings };
  if (state.unavailable) result.notice = unavailableNotice();
  else if (state.warned) result.notice = warningNotice();
  else if (effects.length || covers.size) result.notice = cleanNotice();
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
