import { guidanceKeyForMode, inferDeploySource } from './infer-deploy-source'

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg)
}

assert(inferDeploySource('') === 'unknown', 'empty')
assert(inferDeploySource('nginx:alpine') === 'image', 'name:tag image')
assert(inferDeploySource('ghcr.io/org/app:1') === 'image', 'registry image')
assert(inferDeploySource('https://github.com/org/repo.git') === 'git', 'https git')
assert(inferDeploySource('git@github.com:org/repo.git') === 'git', 'ssh git')
assert(inferDeploySource('docker-compose.yml') === 'compose', 'compose file')
assert(guidanceKeyForMode('image') === 'projectDetail.newApp.guideImage', 'guide image key')

console.log('infer-deploy-source.test.ts ok')