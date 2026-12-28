// Fails when a screen shows text that is not in a translation catalog (ADR-04, EM-47).
// It reads the syntax tree, so it sees text that a search by pattern would miss. Text that reaches
// the screen through a variable is found only when it looks like a sentence or a label.
// Go tests in internal/core/i18n check that every language has every text.
import { globSync, readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import ts from 'typescript';

const FILES = '{web,resources/js,modules}/**/*.{ts,tsx,js,jsx}';
const IGNORED = /node_modules|\.test\.|\.d\.ts$/;

// Names that stay the same in every language.
const PRODUCT_NAMES = new Set([
  'Core MKT', 'Trello', 'Asana', 'ClickUp', 'monday.com', 'Microsoft Planner', 'Notion', 'Jira', 'Perfex CRM', 'PEMD', 'Excel',
]);

// Attributes and properties that people read or hear.
// The hint of the enter key of a phone is one of a few fixed words, which the phone translates.
const VISIBLE_NAME = /^(?!enterKeyHint$)(aria-(label|description|placeholder|roledescription|valuetext)|alt|.*(label|title|subtitle|text|message|description|placeholder|heading|caption|tooltip|hint))$/i;

/** Returns the line and the text of each fixed text in a source file. */
export function findFixedTexts(name, code) {
  const file = ts.createSourceFile(name, code, ts.ScriptTarget.Latest, true);
  const found = new Map();

  const report = (node, text) => {
    const clean = text.replace(/&#?\w+;/g, ' ').replace(/\s+/g, ' ').trim();
    if (!/\p{L}/u.test(clean) || PRODUCT_NAMES.has(clean)) return;
    const { line } = file.getLineAndCharacterOfPosition(node.getStart(file));
    found.set(node.pos, { line: line + 1, text: clean });
  };

  // Follows an expression to the texts that it can result in.
  const reportShown = (node) => {
    if (!node) return;
    if (ts.isStringLiteralLike(node)) report(node, node.text);
    else if (ts.isTemplateExpression(node)) {
      report(node, [node.head.text, ...node.templateSpans.map((span) => span.literal.text)].join(' '));
      node.templateSpans.forEach((span) => reportShown(span.expression));
    } else if (ts.isConditionalExpression(node)) {
      reportShown(node.whenTrue);
      reportShown(node.whenFalse);
    } else if (ts.isBinaryExpression(node)) {
      const operator = node.operatorToken.kind;
      if (operator === ts.SyntaxKind.PlusToken || operator === ts.SyntaxKind.BarBarToken || operator === ts.SyntaxKind.QuestionQuestionToken) {
        reportShown(node.left);
        reportShown(node.right);
      } else if (operator === ts.SyntaxKind.AmpersandAmpersandToken) reportShown(node.right);
    } else if (ts.isArrayLiteralExpression(node)) node.elements.forEach(reportShown);
    else if (ts.isParenthesizedExpression(node) || ts.isAsExpression(node) || ts.isSatisfiesExpression(node) || ts.isNonNullExpression(node))
      reportShown(node.expression);
  };

  const visit = (node) => {
    // The names of keys, such as ⌘K, are not translated.
    if (ts.isJsxElement(node) && node.openingElement.tagName.getText(file) === 'kbd') return;
    if (ts.isJsxText(node)) report(node, node.text);
    else if (ts.isJsxExpression(node) && !ts.isJsxAttribute(node.parent)) reportShown(node.expression);
    else if (ts.isJsxAttribute(node) && VISIBLE_NAME.test(node.name.getText(file))) {
      reportShown(node.initializer && ts.isJsxExpression(node.initializer) ? node.initializer.expression : node.initializer);
    } else if ((ts.isPropertyAssignment(node) || ts.isVariableDeclaration(node) || ts.isBindingElement(node)) && isVisibleName(node.name)) {
      reportShown(node.initializer);
    } else if (ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.EqualsToken && ts.isPropertyAccessExpression(node.left) && isVisibleName(node.left.name)) {
      reportShown(node.right);
    } else if (ts.isStringLiteralLike(node) && /^\p{Lu}[\p{Ll}\s]/u.test(node.text) && !isTechnical(node)) report(node, node.text);
    ts.forEachChild(node, visit);
  };
  visit(file);

  return [...found.values()].sort((a, b) => a.line - b.line);
}

function isVisibleName(name) {
  return (ts.isIdentifier(name) || ts.isStringLiteral(name)) && VISIBLE_NAME.test(name.text);
}

// Texts for developers, types, and comparisons such as event.key === 'Escape'.
function isTechnical(node) {
  const { parent } = node;
  if (ts.isBinaryExpression(parent) && /^[!=]==?$/.test(parent.operatorToken.getText())) return true;
  if (ts.isCaseClause(parent) || ts.isLiteralTypeNode(parent) || ts.isImportDeclaration(parent) || ts.isJsxAttribute(parent)) return true;
  if (ts.isNewExpression(parent)) return parent.expression.getText().endsWith('Error');
  return ts.isCallExpression(parent) && parent.expression.getText().startsWith('console.');
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const files = globSync(FILES).filter((name) => !IGNORED.test(name));
  if (files.length === 0) throw new Error(`No file matches ${FILES}`);
  const problems = files.flatMap((name) =>
    findFixedTexts(name, readFileSync(name, 'utf8')).map(({ line, text }) => `${name}:${line}: "${text}"`),
  );
  if (problems.length > 0) {
    console.error(`ERROR: fixed text on the screen. Add it to lang/core/*.json and show it with t():\n${problems.join('\n')}`);
    process.exit(1);
  }
  console.log(`OK: no fixed text in ${files.length} files.`);
}
