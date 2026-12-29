// 浏览器回归与本地编译共用。只复用通过类型检查且产物完整的构建。
const fs = require('node:fs')
const path = require('node:path')
const {createHash} = require('node:crypto')
const {execFileSync} = require('node:child_process')

const outputs = ['ui.js','ui.css','heic.js','ui.js.gz','ui.css.gz','heic.js.gz',
  'mobile.js','mobile.css','mobile.html','mobile-sw.js','mobile-icon.png','manifest.webmanifest']

function inputs(root) {
  const hash = createHash('sha256').update(JSON.stringify([process.version,process.arch,process.platform]))
  function visit(dir) {
    for(const file of fs.readdirSync(path.join(root,dir),{withFileTypes:true})){
      const name = dir ? dir+'/'+file.name : file.name
      if(dir==='assets' && outputs.includes(file.name)) continue
      if(file.name.endsWith('.test.cjs') && (!dir || dir==='mobile')) continue
      const full = path.join(root,name)
      // npm 的 orvix 自链接指回仓库。工作树的 node_modules 本身也可能是联接。
      if(file.isSymbolicLink() && name!=='node_modules'){
        if(name==='node_modules/orvix') continue
        return false
      }
      if(file.isDirectory() || name==='node_modules'){
        if(!visit(name)) return false
      }else{
        const data = fs.readFileSync(full)
        hash.update(JSON.stringify([name,data.length])).update(data)
      }
    }
    return true
  }
  return visit('') ? hash.digest('hex') : null
}

function signature(root,source) {
  const hash = createHash('sha256').update(source)
  for(const file of outputs){
    const data = fs.readFileSync(path.join(root,'assets',file))
    hash.update(String(data.length)+':').update(data)
  }
  return hash.digest('hex')
}

function build(root,stamp,compile) {
  const source = inputs(root)
  if(!source){
    compile()
    return true
  }
  try {
    if(fs.readFileSync(stamp,'utf8')===signature(root,source)) return false
  }catch(err){
    if(err.code!=='ENOENT') throw err
  }
  compile()
  if(inputs(root)!==source) throw Error('构建期间工作台源码或依赖发生变化，请重试')
  fs.mkdirSync(path.dirname(stamp),{recursive:true})
  fs.writeFileSync(stamp,signature(root,source))
  return true
}

if(require.main===module){
  const stamp = path.join(__dirname,'../build/cache/workbench.sha256')
  const rebuilt = build(__dirname,stamp,()=>{
    const run = args=>execFileSync(process.execPath,args,{cwd:__dirname,stdio:'inherit',windowsHide:true})
    run([require.resolve('typescript/bin/tsc'),'--noEmit','--incremental','--tsBuildInfoFile','../build/cache/workbench.tsbuildinfo'])
    run(['build.cjs'])
  })
  console.log(rebuilt?'Workbench rebuilt':'Workbench unchanged')
}
module.exports = {build,outputs}
