import { addTexts } from './messages'
import { en } from './modules/outside'

// internal/db/log_drains.go, audit_sinks.go, internal/auditstream and agent/src/log_drain_send.rs.
addTexts(en, [
  // internal/db/external_secrets.go and internal/externalsecrets.
  [/^the name has small letters/, 'error.secrets.name'],
  [/^the store does not accept the credentials/, 'error.secrets.refused'],
  [/^the store does not answer/, 'error.secrets.down'],
  [/^write the role id and the secret id/, 'error.secrets.vault'],
  [/^the region is like/, 'error.secrets.region'],
  [/^the panel needs a public address with https/, 'error.secrets.publicUrl'],
  [/^(?<n>\d+) stores at most$/, 'error.secrets.many'],
  [/^some apps use it, and their next deploy would fail: (?<apps>.+)$/, 'error.secrets.used'],
  [/^somebody changed this store/, 'error.secrets.changed'],
  [/^the store .* cannot be read: it was saved with another/, 'error.secrets.sealed'],
  [/^write a name of 80/, 'error.outside.name'],
  [/^the address of syslog is like/, 'error.outside.host'],
  [/^the address is not valid$/, 'error.outside.address'],
  [/^the address of otlp has no question mark/, 'error.outside.question'],
  [/^the address cannot be used: .*dns lookup/, 'error.outside.unknown'],
  [/^the address cannot be used: .*(blocked|loopback|private)/, 'error.outside.private'],
  [/not allowed$/, 'error.outside.private'],
  [/^the address cannot be used/, 'error.outside.unusable'],
  [/^the address needs https$/, 'error.outside.https'],
  [/^the header "(?<name>.*)" cannot be used$/, 'error.outside.header'],
  [/^the value of the header/, 'error.outside.headerValue'],
  [/^(?<n>\d+) (drains|sinks) at most$/, 'error.outside.many'],
  [/^write the bucket, the id of the key/, 'error.outside.bucket'],
  [/^the folder is not valid$/, 'error.outside.folder'],
  [/^the destination does not answer$/, 'error.outside.silent'],
  [/^the destination answered (?<code>401|403)$/, 'error.outside.refused'],
  [/^the destination answered (?<code>\d+)$/, 'error.outside.code'],
  [/^the node could not keep them/, 'error.outside.disk'],
  [/^an app wrote a line of more than/, 'error.outside.longLine'],
  [/^the destination has no valid certificate$/, 'error.outside.certificate'],
  [/^the connection broke$/, 'error.outside.broken'],
  [/^the (drain|sink) .* cannot be read: it was saved with another/, 'error.outside.sealed'],
])
