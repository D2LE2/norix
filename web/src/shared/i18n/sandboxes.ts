import { addTexts } from './messages'
import { en } from './modules/sandboxes'

// internal/db/sandbox*.go, internal/api/sandbox*.go and agent/src/sandbox*.rs.
addTexts(en, [
  [/^it used all of its memory$/, 'error.sandbox.noMemory'],
  [/^it wrote more than its disk$/, 'error.sandbox.noDisk'],
  [/^it has too many files to measure/, 'error.sandbox.tooManyFiles'],
  [/^its container is not on the node/, 'error.sandbox.noContainer'],
  [/^this terminal was opened in another place/, 'error.sandbox.session'],
  [/this project already has a sandbox called (?<name>.+)$/, 'error.sandbox.taken'],
  [/^invalid sandbox: "(?<address>.*)" is not a name, an IPv4 address/, 'error.sandbox.address'],
  [/^invalid sandbox: "(?<name>.*)" is not a name for a variable/, 'error.sandbox.variable'],
  [/^invalid sandbox: (?<address>\S+) cannot be opened/, 'error.sandbox.server'],
  [/^invalid sandbox: (?<address>\S+) is in a private network/, 'error.sandbox.private'],
  [/^no node can limit the internet/, 'error.sandbox.network'],
  [/^the node (?<node>.+) cannot limit the internet/, 'error.sandbox.nodeNetwork'],
  [/^the node (?<node>.+) does not answer, and the sandbox/, 'error.sandbox.away'],
  [/^saved, but the node (?<node>.+) does not answer/, 'error.sandbox.savedAway'],
  [/^the sandbox .+ is still starting/, 'error.sandbox.starting'],
  [/^the sandbox .+ (is not running|is \w+, and it cannot change)/, 'error.sandbox.notRunning'],
  [/^the sandbox .+ ended$/, 'error.sandbox.ended'],
  [/^(?<file>\/.*) does not exist in the sandbox$/, 'error.sandbox.gone'],
  [/^(?<file>\/.*): (it did not arrive complete)/, 'error.sandbox.cut'],
  [/^(?<file>\/.*): .*(Permission denied|Read-only file system|Operation not permitted)/, 'error.sandbox.denied'],
  [/^(?<agent>.+) could not be installed \(code (?<code>\d+)\)/, 'error.sandbox.install'],
  [/^a sandbox can have (?<n>\d+) open ports$/, 'error.sandbox.ports'],
])
