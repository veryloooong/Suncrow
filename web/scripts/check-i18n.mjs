import ts from "typescript";

import { readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

// English source text is the key. Check every shipped dictionary for duplicate
// keys, missing literal t()/tRich() keys, and dynamic t() calls whose argument
// has a finite string-literal union type (e.g. enum tables and UI option lists).
const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const localeDir = join(root, "src/i18n/locales");
const localeNames = readdirSync(localeDir)
  .filter((name) => name.endsWith(".json"))
  .sort();

function loadDictionary(name) {
  const text = readFileSync(join(localeDir, name), "utf8");
  const dict = JSON.parse(text);
  const duplicates = [];
  const source = ts.parseJsonText(name, text);
  const expr = source.statements[0]?.expression;
  if (expr && ts.isObjectLiteralExpression(expr)) {
    const seen = new Set();
    for (const prop of expr.properties) {
      if (
        ts.isPropertyAssignment(prop) &&
        (ts.isStringLiteral(prop.name) || ts.isNoSubstitutionTemplateLiteral(prop.name))
      ) {
        const key = prop.name.text;
        if (seen.has(key)) duplicates.push(key);
        seen.add(key);
      }
    }
  }
  return { name, dict, duplicates };
}

const dictionaries = localeNames.map(loadDictionary);

const configFile = ts.readConfigFile(join(root, "tsconfig.json"), ts.sys.readFile);
const parsed = ts.parseJsonConfigFileContent(configFile.config, ts.sys, root);
const program = ts.createProgram(parsed.fileNames, {
  ...parsed.options,
  incremental: false,
  noEmit: true,
  skipLibCheck: true,
});
const checker = program.getTypeChecker();

function isTranslationCall(node) {
  if (!ts.isCallExpression(node) || !ts.isIdentifier(node.expression)) return false;
  if (node.expression.text === "tRich") return true;
  if (node.expression.text !== "t") return false;
  let symbol = checker.getSymbolAtLocation(node.expression);
  if (symbol && symbol.flags & ts.SymbolFlags.Alias) symbol = checker.getAliasedSymbol(symbol);
  return (symbol?.getDeclarations() ?? []).some((decl) =>
    decl.getSourceFile().fileName.replace(/\\/g, "/").endsWith("/src/i18n/index.ts"),
  );
}

function literalKeysOfType(type) {
  if (type.isStringLiteral()) return [type.value];
  if (type.isUnion()) {
    const out = [];
    for (const part of type.types) {
      if (!part.isStringLiteral()) return null;
      out.push(part.value);
    }
    return out;
  }
  return null;
}

const literalCalls = new Map();
const dynamicKeys = new Map();
const unresolved = [];
const rootPrefix = root.replace(/\\/g, "/");
const programFiles = parsed.fileNames.filter((file) => {
  const normalized = file.replace(/\\/g, "/");
  return normalized.includes("/src/") && /\.(ts|tsx)$/.test(normalized);
});

for (const file of programFiles) {
  const sourceFile = program.getSourceFile(file);
  if (!sourceFile) continue;
  const rel = file.replace(/\\/g, "/").slice(rootPrefix.length + 1);
  const visit = (node) => {
    if (isTranslationCall(node) && node.arguments[0]) {
      const arg = node.arguments[0];
      const line = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile)).line + 1;
      const site = `${rel}:${line}`;
      if (ts.isStringLiteral(arg) || ts.isNoSubstitutionTemplateLiteral(arg)) {
        if (!literalCalls.has(arg.text)) literalCalls.set(arg.text, site);
      } else {
        const keys = literalKeysOfType(checker.getTypeAtLocation(arg));
        if (keys) {
          for (const key of keys) if (!dynamicKeys.has(key)) dynamicKeys.set(key, site);
        } else {
          unresolved.push(`${site} t(${arg.getText(sourceFile).replace(/\s+/g, " ")})`);
        }
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
}

const calls = new Map([...dynamicKeys, ...literalCalls]);

function placeholders(s) {
  return [...s.matchAll(/\{(\w+)\}/g)]
    .map((m) => m[1])
    .sort()
    .join(",");
}

const allKeys = new Set([...dictionaries.flatMap(({ dict }) => Object.keys(dict)), ...calls.keys()]);
const errors = [];
if (!dictionaries.length) errors.push("No locale dictionaries found");
for (const { name, dict, duplicates } of dictionaries) {
  for (const key of duplicates) {
    errors.push(`${name}: duplicate key ${JSON.stringify(key)}`);
  }
  for (const key of new Set([...allKeys, ...calls.keys()])) {
    if (!Object.hasOwn(dict, key)) {
      errors.push(`${name}: missing ${JSON.stringify(key)} (${calls.get(key) ?? "dictionary parity"})`);
      continue;
    }
    const value = dict[key];
    if (typeof value !== "string" || !value.trim()) {
      errors.push(`${name}: empty or non-string value for ${JSON.stringify(key)}`);
    } else if (placeholders(value) !== placeholders(key)) {
      errors.push(`${name}: placeholder mismatch for ${JSON.stringify(key)}`);
    }
  }
  console.log(
    `i18n: ${literalCalls.size} literal + ${dynamicKeys.size} dynamic keys checked against ${Object.keys(dict).length} ${name} entries`,
  );
}
if (unresolved.length > 0) {
  console.log(
    `i18n: ${unresolved.length} dynamic call site(s) are not statically resolvable; pass --list-dynamic to list them`,
  );
  if (process.argv.includes("--list-dynamic")) {
    for (const site of unresolved) console.log(`  ${site}`);
  }
}
if (errors.length) {
  console.error(errors.join("\n"));
  process.exit(1);
}
