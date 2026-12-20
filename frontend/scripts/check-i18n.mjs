import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { pathToFileURL } from "node:url";

const MESSAGES_DIR = path.resolve("src/lib/i18n/messages");
const EN_FILE = path.join(MESSAGES_DIR, "en.ts");
const LOCALES = ["zh", "de", "fr", "es", "ru", "pt", "sv"];

// Same token syntax as `formatMessage` in src/lib/i18n.ts.
const PLACEHOLDER_PATTERN = /\{(\w+)\}/g;

// Keys come from the source text rather than the evaluated object so that a
// key defined twice is still visible: the object literal silently keeps the
// last one.
function extractKeys(fileContent) {
  const keyPattern = /^\s*"([^"\\]+)"\s*:/gm;
  const keys = [];

  for (const match of fileContent.matchAll(keyPattern)) {
    keys.push(match[1]);
  }

  return keys;
}

// Locale files are plain TypeScript object literals with type-only imports,
// which Node can load directly (type stripping).
async function loadMessages(file) {
  const module = await import(pathToFileURL(file).href);
  const exported = Object.values(module);
  if (exported.length !== 1) {
    throw new Error(`${file} must export exactly one messages object`);
  }
  return exported[0];
}

function placeholders(message) {
  const names = Array.from(message.matchAll(PLACEHOLDER_PATTERN), (m) => m[1]);
  return [...new Set(names)].sort();
}

function duplicates(keys) {
  const seen = new Set();
  const repeated = new Set();
  for (const key of keys) {
    if (seen.has(key)) repeated.add(key);
    seen.add(key);
  }
  return [...repeated];
}

function printMismatch(type, locale, keys) {
  console.error(`[${locale}] ${type} (${keys.length})`);
  for (const key of keys) {
    console.error(`  - ${key}`);
  }
}

const enSource = fs.readFileSync(EN_FILE, "utf8");
const enKeys = extractKeys(enSource);
const enSet = new Set(enKeys);
const enMessages = await loadMessages(EN_FILE);

let hasError = false;

function check(type, locale, keys) {
  if (keys.length > 0) {
    hasError = true;
    printMismatch(type, locale, keys);
  }
}

// English is the source of truth for placeholders, so its own duplicates and
// empty values are reported too.
check("Duplicate keys", "en", duplicates(enKeys));
check(
  "Empty values",
  "en",
  Object.keys(enMessages).filter((key) => enMessages[key].trim() === ""),
);

for (const locale of LOCALES) {
  const localeFile = path.join(MESSAGES_DIR, `${locale}.ts`);
  if (!fs.existsSync(localeFile)) {
    hasError = true;
    console.error(`[${locale}] Missing locale file: ${localeFile}`);
    continue;
  }

  const localeSource = fs.readFileSync(localeFile, "utf8");
  const localeKeys = extractKeys(localeSource);
  const localeSet = new Set(localeKeys);
  const localeMessages = await loadMessages(localeFile);

  const missing = enKeys.filter((key) => !localeSet.has(key));
  const extra = localeKeys.filter((key) => !enSet.has(key));
  const duplicated = duplicates(localeKeys);
  const empty = Object.keys(localeMessages).filter(
    (key) => localeMessages[key].trim() === "",
  );
  const placeholderMismatch = Object.keys(localeMessages)
    .filter((key) => enSet.has(key) && localeMessages[key].trim() !== "")
    .map((key) => ({
      key,
      expected: placeholders(enMessages[key]).join(", "),
      actual: placeholders(localeMessages[key]).join(", "),
    }))
    .filter(({ expected, actual }) => expected !== actual)
    .map(
      ({ key, expected, actual }) =>
        `${key} (expected [${expected}], found [${actual}])`,
    );

  check("Missing keys", locale, missing);
  check("Unknown keys", locale, extra);
  check("Duplicate keys", locale, duplicated);
  check("Empty values", locale, empty);
  check("Placeholder mismatch", locale, placeholderMismatch);

  if (
    missing.length === 0 &&
    extra.length === 0 &&
    duplicated.length === 0 &&
    empty.length === 0 &&
    placeholderMismatch.length === 0
  ) {
    console.log(`[${locale}] OK (${localeKeys.length} keys)`);
  }
}

if (hasError) {
  process.exitCode = 1;
} else {
  console.log("All locale dictionaries are complete.");
}
