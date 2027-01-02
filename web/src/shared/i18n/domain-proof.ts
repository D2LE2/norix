import { addTexts } from './messages'
import { en } from './modules/domain-proof'

// Only with the pages that give a name to something.
addTexts(en, [
  // internal/db/domain_proof.go
  [/^(?<name>\S+): prove that it is yours\. Create the TXT record (?<record>\S+) with the value (?<value>\S+),/, 'proof.stack'],
  // internal/db/domains.go (#828)
  [/^\S+ is of the sandbox "(?<name>.+)": close/, 'error.domainOfSandbox'],
  [/^\S+ is of a sandbox of another organization$/, 'error.domainOfAnother'],
  [/^(?<name>\S+) is the address of the panel: an app/, 'error.domainOfPanel'],
])
