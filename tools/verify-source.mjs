import fs from 'node:fs/promises';
import assert from 'node:assert/strict';
import path from 'node:path';
import crypto from 'node:crypto';
import {execFile} from 'node:child_process';
import {promisify} from 'node:util';
import {fileURLToPath} from 'node:url';
const exec=promisify(execFile);
const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),'..');
const originalExportModule='github.com/MalenkiySolovey/solovey-backend';
const originalProductModule='github.com/MalenkiySolovey/solovey-ui';
// M3.3's accepted Backend export is immutable. Maintained files are compared
// to their original Product sources at this revision, not frozen afterwards.
const exportedRevision='73338525c2eac5de146004d515547ce813bc36ac';
const digest=b=>crypto.createHash('sha256').update(b).digest('hex');
const projection=JSON.parse(await fs.readFile(path.join(root,'.github/solovey-sources.json'),'utf8'));
const {version,references,registryProjectionSHA256}=projection;
assert.equal(version,1,'Unsupported source projection version');
assert.deepEqual(Object.keys(references),['backend.module','contracts.module','host.module','node.module','product.module'],'Unexpected source projection fields');
assert.equal(registryProjectionSHA256,digest(JSON.stringify({version,references})),'Source projection digest drift');
for(const value of Object.values(references))assert.match(value,/^github\.com\/[A-Za-z0-9-]+\/solovey-[a-z-]+$/);
const ownModule=references['backend.module'];
const shared=['contracts.module','host.module'].map(key=>references[key]);
const accepted=new Set([ownModule,...shared]);
const privateOwners=new Set(['node.module','product.module'].map(key=>references[key].split('/').at(-1)));
const nativeModule=specifier=>/^github\.com\/[^/]+\/solovey-[a-z0-9-]+(?=\/|$)/i.exec(specifier)?.[0];
const rejectUnexpectedModule=specifier=>{
 const module=nativeModule(specifier);
 if(module&&privateOwners.has(module.split('/').at(-1).toLowerCase()))throw Error('Private owner dependency is prohibited: '+module);
 if(module&&!accepted.has(module))throw Error('Unexpected first-party dependency: '+module);
};
const provenance=JSON.parse(await fs.readFile(path.join(root,'SOURCE_PROVENANCE.json'),'utf8'));
if(provenance.sourceRepository!==`https://${originalProductModule}`||!/^[a-f0-9]{40}$/.test(provenance.sourceCommit)||!/^[a-f0-9]{40}$/.test(provenance.sourceTree)||!provenance.files.length)throw Error('Invalid original source identity');
const selected=new Set();
// New Backend-owned source is reviewed and pinned by the Backend Git tree,
// not retroactively attributed to the historical Product export.
const native=new Set([
 'storage/jsonvalue/compat.go','storage/jsonvalue/compat_test.go','storage/sqlite/transaction.go','storage/sqlite/transaction_test.go',
 'users/entitlement/entitlement.go','users/entitlement/entitlement_test.go',
 'storage/componentmigration/journal.go','storage/componentmigration/journal_test.go',
 'storage/componentmigration/lifecycle.go','storage/componentmigration/lifecycle_test.go',
 'storage/componentmigration/removal.go','storage/componentmigration/removal_test.go',
 'storage/pressurejournal/repository.go','storage/pressurejournal/repository_test.go',
]);
for(const file of provenance.files){
 if(!file.output||file.output.includes('\\')||path.posix.normalize(file.output)!==file.output||file.output.startsWith('../')||path.isAbsolute(file.output)||selected.has(file.output))throw Error('Invalid source projection path');
 if(file.source!=='LICENSE'&&file.source!=='backend/'+file.output)throw Error('Source owner path differs');
 if(!/^[a-f0-9]{40}$/.test(file.sourceBlob)||!/^[a-f0-9]{64}$/.test(file.sourceSHA256)||!/^[a-f0-9]{64}$/.test(file.outputSHA256))throw Error('Invalid source hash');
 if(file.retired===true)continue;
 let content=await fs.readFile(path.join(root,file.output));
 if(digest(content)!==file.outputSHA256){
  const originalExport=await exec('git',['cat-file','blob',`${exportedRevision}:${file.output}`],{cwd:root,encoding:'buffer',maxBuffer:16<<20,windowsHide:true});
  content=originalExport.stdout;
 }
 if(digest(content)!==file.outputSHA256)throw Error('Exported source differs: '+file.output);
 const original=file.output.endsWith('.go')?Buffer.from(content.toString('utf8').replaceAll(originalExportModule,`${originalProductModule}/backend`)):content;
 if(digest(original)!==file.sourceSHA256)throw Error('Source adaptation exceeds the canonical import rewrite: '+file.output);
 selected.add(file.output);
}
async function walk(directory){let files=[];for(const item of await fs.readdir(directory,{withFileTypes:true})){if(item.name==='.git')continue;const full=path.join(directory,item.name);if(item.isSymbolicLink())throw Error('Unexpected source symlink');if(item.isDirectory())files.push(...await walk(full));else files.push(full);}return files;}
for(const full of await walk(root)){
 const relative=path.relative(root,full).split(path.sep).join('/');
 if(!relative.endsWith('.go'))continue;
 if(!selected.has(relative)&&!native.delete(relative))throw Error('Go source has no provenance: '+relative);
 const content=await fs.readFile(full,'utf8');
 for(const [specifier] of content.matchAll(/github\.com\/[^/\s"`]+\/solovey-[a-z0-9-]+(?=\/|["`\s])/gi))rejectUnexpectedModule(specifier);
 if(/-----BEGIN (?:RSA |EC |OPENSSH |ENCRYPTED )?PRIVATE KEY-----|gh[pousr]_[A-Za-z0-9_]{30,}|AKIA[0-9A-Z]{16}/.test(content))throw Error('Possible private credential in exported source: '+relative);
}
if(native.size)throw Error('Missing reviewed Backend source: '+[...native].join(', '));
function parseStream(text){let values=[],start=-1,depth=0,quoted=false,escaped=false;for(let i=0;i<text.length;i++){const c=text[i];if(start<0){if(/\s/.test(c))continue;if(c!=='{')throw Error('Unexpected JSON stream');start=i;}if(quoted){if(escaped)escaped=false;else if(c==='\\')escaped=true;else if(c==='"')quoted=false;}else if(c==='"')quoted=true;else if(c==='{')depth++;else if(c==='}'){depth--;if(!depth){values.push(JSON.parse(text.slice(start,i+1)));start=-1;}}}if(start!==-1)throw Error('Truncated JSON stream');return values;}
const options={cwd:root,env:{...process.env,GOWORK:'off',GOFLAGS:'-mod=readonly'},windowsHide:true,maxBuffer:64<<20};
const lock=JSON.parse((await exec('go',['mod','edit','-json'],options)).stdout);
assert.equal(lock.Module.Path,ownModule,'Unexpected Backend module identity');
const requires=new Map(lock.Require.map(item=>[item.Path,item.Version]));
const sums=new Set((await fs.readFile(path.join(root,'go.sum'),'utf8')).split(/\r?\n/));
const modules=parseStream((await exec('go',['list','-m','-json','all'],options)).stdout);
if(modules.some(x=>x.Replace))throw Error('Module replacements are prohibited');
for(const module of modules)rejectUnexpectedModule(module.Path);
for(const name of shared){
 const selectedModule=modules.find(x=>x.Path===name);
 const version=requires.get(name);
 if(!version||selectedModule?.Version!==version||!sums.has(`${name} ${version} ${selectedModule.Sum}`)||
  !sums.has(`${name} ${version}/go.mod ${selectedModule.GoModSum}`))throw Error('Shared dependency identity differs from the lock: '+name);
}
const packages=parseStream((await exec('go',['list','-deps','-test','-json','./...'],options)).stdout);
for(const pkg of packages){
 if(pkg.Error||pkg.DepsErrors)throw Error('Package closure error');
 rejectUnexpectedModule(pkg.ImportPath);
 if(pkg.Module&&!pkg.Module.Main&&!pkg.Module.Version)throw Error('Dependency has no immutable version');
}
console.log(JSON.stringify({sourceCommit:provenance.sourceCommit,sourceTree:provenance.sourceTree,files:selected.size,privateProductImports:0,sharedPins:'verified',provenance:'verified'}));
