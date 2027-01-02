import { addTexts } from './messages'
import { en } from './modules/usage'

// Only with the pages that show what something uses.
addTexts(en, [
  // internal/db/database_memory.go
  [/ uses (?<used>\d+ MB) now: choose more/, 'usage.tooLittle'],
  [/^(?<node>.+) needs a newer agent to limit/, 'usage.oldLimit'],
  [/^(?<node>.+) has (?<total>\d+ MB) in total: choose less/, 'usage.tooMuch'],
])
