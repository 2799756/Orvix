const test = require('node:test')
const assert = require('node:assert/strict')
const {select} = require('./regression.cjs')

test('本地编译按源码、依赖和产物内容复用，构建失败不写入通过标记',t=>{
  const fs=require('node:fs'),path=require('node:path')
  const {build,outputs}=require('./workbench/local-build.cjs')
  const dir=fs.mkdtempSync(path.join(require('node:os').tmpdir(),'orvix-build-'))
  t.after(()=>fs.rmSync(dir,{recursive:true,force:true}))
  const root=path.join(dir,'workbench'),stamp=path.join(dir,'cache','workbench.sha256')
  const write=(name,data)=>fs.writeFileSync(path.join(root,name),data)
  fs.mkdirSync(path.join(root,'assets'),{recursive:true})
  fs.mkdirSync(path.join(root,'node_modules'))
  fs.symlinkSync(dir,path.join(root,'node_modules','orvix'),'junction')
  const compile=()=>outputs.forEach(file=>write('assets/'+file,'valid'))
  const run=()=>build(root,stamp,compile)
  write('panel.ts','a')
  assert.equal(run(),true)
  write('panel.test.cjs','test')
  assert.equal(run(),false)
  write('panel.ts','b')
  assert.throws(()=>build(root,stamp,()=>{throw Error('failed')}),/failed/)
  assert.equal(run(),true)
  write('node_modules/module.js','new')
  assert.equal(run(),true)
  write('assets/ui.js.gz','wrong')
  assert.equal(run(),true)
  fs.unlinkSync(path.join(root,'assets','mobile.js'))
  assert.equal(run(),true)
  fs.writeFileSync(stamp,'broken')
  assert.equal(run(),true)
  write('panel.ts','c')
  assert.throws(()=>build(root,stamp,()=>write('panel.ts','d')),/构建期间/)
  assert.equal(run(),true)
  assert.equal(run(),false)
})

test('局部浏览器场景合并去重，共享入口或直接指定测试保留全部场景',()=>{
  const pick=(...files)=>select(files.map(file=>'workbench/'+file))
  assert.deepEqual(pick('session_list.html').chatCases,['new','draft'])
  assert.deepEqual(pick('styles/sidebar.css','composer.html').chatCases,['new','draft','narrow','recall'])
  for(const file of ['chat.ts','panel.html','types.ts','inspectUI.cjs','chatStream.browser.test.cjs']){
    assert.deepEqual(pick('composer.html',file).chatCases,[])
  }
  assert.deepEqual(pick('desk_dialog.html').deskCases,['reference','stash','markup'])
  assert.deepEqual(pick('desk_split.html','desk_dialog.html').deskCases,pick('desk.ts').deskCases)
  assert.deepEqual(pick('desk_split.html','desk.browser.test.cjs').deskCases,[])
})

test('显式回归组与同名 Go 测试取并集，排除真实 CLI 集成', () => {
  for (const [file, group, local] of [
    ['agents.go','ReplyGuidance','AgentIsolation'],
    ['dashboard.go','WorkflowPlan','DashboardEvents'],
    ['codex_server.go','AgentValidation','LocalAttachments'],
  ]) {
    const {go} = select([file])
    assert.ok(go.includes(group))
    assert.ok(go.includes(local), file)
    assert.ok(!go.some(name => ['AgentCLIHelp','LocalCodexHandshake','CodexLocalThread'].includes(name)))
  }
})

test('服务回归覆盖轮询、节能、乱序快照及日志恢复', () => {
  const {node} = select(['workbench/services.ts'])
  const pattern = new RegExp(node.join('|'))
  for (const name of ['服务卡片展示依赖','空闲态停止桌面轮询','服务快照乱序','SSE 日志流在窗口隐藏']) {
    assert.match(name, pattern)
  }
})

test('对话相关改动同时覆盖启动、草稿和浏览器操作', () => {
  for (const file of ['chat.ts','panel.ts','services.ts','session_list.html','composer.html','styles/sidebar.css']) {
    const {node,browser}=select(['workbench/'+file])
    assert.ok(node.length)
    for (const name of ['启动恢复有效会话','项目排序','切换会话标记未发送草稿','删除或归档当前项目']) {
      assert.match(name,new RegExp(node.join('|')),file)
    }
    assert.ok(browser.includes('chatStream'),file)
  }
})

test('浏览器按模块选择，合并重复项，不影响无关改动', () => {
  for (const [file,name] of [['desk_split.html','desk'],['styles/layout.css','statusBar'],['workflow.ts','workflow'],['chatStream.browser.test.cjs','chatStream']]) {
    const paths=['workbench/'+file,'workbench/'+name+'.browser.test.cjs']
    assert.deepEqual(select(paths).browser,[name])
    assert.deepEqual(select([paths[0]]).browser,[name])
  }
  assert.deepEqual(select(['process.go']).browser,[])
  assert.deepEqual(select(['workbench/styles/unknown.css']).missing,['workbench/styles/unknown.css'])
})

test('单改锚点样式也要检查滚动预览和状态栏，合并显式用例时不重复', () => {
  const css='workbench/styles/chat-tools.css'
  for(const paths of [[css],[css,'workbench/chatStream.browser.test.cjs','workbench/statusBar.browser.test.cjs']]){
    assert.deepEqual(select(paths).browser.sort(),['chatStream','statusBar'])
  }
})

test('工作台多模块合并场景且每个场景都在浏览器脚本中登记', () => {
  const {browser,deskCases}=select(['desk.ts','styles/desk.css','settings.ts','automation.ts','serviceOverview.ts'].map(p=>'workbench/'+p))
  assert.deepEqual(browser,['desk'])
  assert.equal(new Set(deskCases).size,deskCases.length)
  for(const id of ['split','settings','automation','services'])assert.ok(deskCases.includes(id))
  const script=require('node:fs').readFileSync(require.resolve('./workbench/desk.browser.test.cjs'),'utf8')
  for(const id of deskCases)assert.match(script,new RegExp("\\[\\s*['\"]"+id+"['\"]\\s*,\\s*['\"]\\d+,\\d+"),id)
})
