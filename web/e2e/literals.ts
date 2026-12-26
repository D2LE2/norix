import { readFileSync, readdirSync } from 'node:fs'
import { join, relative } from 'node:path'
import { parseAst } from 'vite'

type Node = { type: string; start: number; [key: string]: unknown }
export type Literal = { file: string; line: number; text: string }

/** Attributes and properties that a person reads. */
const READ = /^(placeholder|title|label|hint|description|alt|aria-label|\w+Label|success|subtitle|kind|empty\w*|text)$/
/** Calls whose text ends on the screen. */
const SHOWN = /^(set(Error|Notice|Message|\w+Error|\w+Notice|\w+Message|\w+Lines)|Error|toast|success|error|info|warning|confirm|alert)$/

/** A key of the translations, such as nav.projects. */
const KEY = /^[\w-]+(\.[\w-]+)+$/

const SENTENCE = /^[A-Z][a-z]+ [a-z]/

const isNode = (value: unknown): value is Node => typeof value === 'object' && value !== null && 'type' in value

/** Texts written in the code of the pages, which nobody translates (#317). */
export function findLiterals(root: string): Literal[] {
  const found = new Map<string, Literal>()
  for (const entry of readdirSync(root, { recursive: true, encoding: 'utf8' })) {
    if (!/\.tsx?$/.test(entry) || /(^|\/)(gen|i18n)\/|\.test\.|\.d\.ts$/.test(entry)) continue
    const path = join(root, entry)
    const code = readFileSync(path, 'utf8')
    scan(parseAst(code, { lang: entry.endsWith('x') ? 'tsx' : 'ts' }) as unknown as Node, (node, raw) => {
      const text = raw.replace(/&\w+;/g, ' ').replace(/\s+/g, ' ').trim()
      if (/[A-Za-z]{2}/.test(text)) found.set(`${path}:${node.start}`, { file: relative(root, path), line: code.slice(0, node.start).split('\n').length, text })
    })
  }
  return [...found.values()]
}

function scan(root: Node, add: (node: Node, text: string) => void) {
  // The texts of an expression: 'a', `a ${b}`, x ? 'a' : 'b', x || 'a'
  function texts(node: unknown) {
    if (!isNode(node)) return
    if (node.type === 'Literal' && typeof node.value === 'string' && !KEY.test(node.value)) add(node, node.value)
    if (node.type === 'TemplateLiteral') add(node, (node.quasis as { value: { raw: string } }[]).map((q) => q.value.raw).join(' … '))
    if (node.type === 'ConditionalExpression') { texts(node.consequent); texts(node.alternate) }
    if (node.type === 'LogicalExpression' || (node.type === 'BinaryExpression' && node.operator === '+')) { texts(node.left); texts(node.right) }
  }
  function visit(node: Node) {
    // A sentence is for a person, wherever it is.
    if (node.type === 'Literal' && typeof node.value === 'string' && SENTENCE.test(node.value)) add(node, node.value)
    if (node.type === 'TemplateLiteral' && SENTENCE.test((node.quasis as { value: { raw: string } }[])[0].value.raw)) texts(node)
    if (node.type === 'JSXElement' || node.type === 'JSXFragment') {
      for (const child of node.children as Node[]) {
        if (child.type === 'JSXText') add(child, child.value as string)
        if (child.type === 'JSXExpressionContainer') texts(child.expression)
      }
    }
    if (node.type === 'JSXAttribute' && READ.test((node.name as Node).name as string)) {
      const value = node.value as Node | null
      if (value?.type === 'Literal') add(value, value.value as string)
      else texts(value?.expression)
    }
    if (node.type === 'Property' && READ.test(((node.key as Node).name ?? (node.key as Node).value) as string)) texts(node.value)
    if (node.type === 'CallExpression' || node.type === 'NewExpression') {
      const callee = node.callee as Node
      const name = ((callee.property as Node | undefined)?.name ?? callee.name) as string
      if (SHOWN.test(name)) (node.arguments as Node[]).forEach(texts)
    }
    for (const value of Object.values(node)) {
      if (Array.isArray(value)) value.filter(isNode).forEach(visit)
      else if (isNode(value)) visit(value)
    }
  }
  visit(root)
}
