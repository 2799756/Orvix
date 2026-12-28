const {test} = require('node:test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const {spawnSync} = require('node:child_process')
const {pathToFileURL} = require('node:url')

test('聊天浏览器：分片列表逐步更新后仍能停止、保留草稿并新建会话', () => checkStream(false))
test('聊天浏览器：完成前逐帧核对表格、链接和末句', () => checkStream(true))

function checkStream(table) {
  const exe = [process.env.PROGRAMFILES, process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(root => ['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p => path.join(root,p)))
    .find(p => fs.existsSync(p))
  assert.ok(exe)
  const dir = fs.mkdtempSync(path.join(require('node:os').tmpdir(),'orvix-stream-'))
  for (const name of ['ui.js','ui.css','mascot.png']) fs.copyFileSync(path.join(__dirname,'assets',name),path.join(dir,name))
  const bundle=path.join(dir,'ui.js')
  fs.writeFileSync(bundle,fs.readFileSync(bundle,'utf8').replaceAll('/mascot.png','./mascot.png'))
  const html = path.join(dir,'check.html')
  fs.writeFileSync(html,`<!doctype html><meta charset=utf-8><link rel=stylesheet href=ui.css><div id=app></div>
  <script>
  window.__orvixShell=true
  window.chrome.webview={postMessage(){}}
  const commands=[]
  window.workbenchCommand=async c=>commands.push(c)
  window.fetch=async()=>new Response('{}')
  </script><script src=ui.js></script><script>
  const wait=()=>new Promise(resolve=>setTimeout(resolve,90))
  const q=selector=>document.querySelector(selector)
  const session={ID:21,Project:'p',Title:'流式对话',Lead:'Codex',Status:'进行中',Started:Date.now(),
    SendID:10,Partial:'',Messages:[{User:true,Body:'测试消息',Label:'你'}]}
  async function push(){
    receiveWorkspace({Chats:[structuredClone(session)],State:{Projects:[{ID:'p',Name:'Orvix'}]},Models:[],Selected:21})
    await wait()
  }
  async function check(){
    await push()
    const editor=q('textarea')
    editor.value='下一条草稿'
    editor.dispatchEvent(new Event('input',{bubbles:true}))
    await wait()
    // 多帧中保持不变的列表，在下一个条目的短横线补齐后需要整体更新。
    const errors=[]
    console.error=(...args)=>errors.push(String(args[0]))
    window.addEventListener('error',e=>errors.push(e.message))
    window.addEventListener('unhandledrejection',e=>errors.push(String(e.reason)))
    const body=()=>q('.isAgent:last-child .mdBody')
    if (${table}) {
      const chunks=['已完成修改。\\n\\n| 操作 | 实际行为 |\\n| --- | --- |\\n',
        '| 多','个对话 | ','标签隔离 |','\\n| AI 执行结束 |',' 保留标签 |',
        '\\n| 手动收起浏览器 |',' 保持后台运行 |','\\n\\n验证结果。\\n\\n',
        '[正常窗口截图](C:/Temp/or','vix.png)','\\n\\n点击「','全局设置 → 重启并更新」。']
      for (const [i,text] of chunks.entries()) {
        receiveDelta(21,text)
        await wait()
        const el=body()
        if(errors.length)throw Error('第'+i+'帧 '+errors[0])
        if(!el || el.querySelectorAll('table').length!==1)throw Error('表格异常 '+i)
        const rows=el.querySelectorAll('tbody tr')
        for(const [n,end] of [3,5,7].entries()){
          if(i>=end && rows[n]?.cells[1]?.textContent!==chunks[end].replace('|','').trim())throw Error('表格内容异常 '+i)
        }
        if(i>=7 && (rows.length!==3 || el.innerText.includes('|')))throw Error('残留表格碎片')
        if(i>=10 && (!el.querySelector('[data-local-file]') || el.innerText.includes('C:/Temp')))throw Error('链接残片')
      }
      if(!body().innerText.includes('点击「全局设置 → 重启并更新」。') || editor.value!=='下一条草稿')throw Error('末句或草稿异常')
      document.title='OK'
      return
    }
    const parts=['源码里有几个实现：\\n\\n','- [createWorktreeWhileTyping](https://example.org/a) 提前创建工作树。','\\n-',' ','[ChatView.tsx](https://example.org/b) 乐观更新。','\\n-',' [cache.ts](https://example.org/c) 增量更新。','\\n\\n不过，','还有限制。']
    for(const text of parts){
      receiveDelta(21,text)
      await wait()
    }
    if(errors.length)throw Error(errors[0])
    if(body().querySelectorAll('li').length!==3||!body().innerText.includes('乐观更新')||!body().innerText.includes('还有限制'))throw Error('流式列表丢失或短横线残留')
    if(editor.value!=='下一条草稿')throw Error('流式输出覆盖草稿')
    session.Status='已完成'
    session.Messages.push({Label:'Codex · 回答',Body:parts.join(''),Millis:5000})
    await push()
    if(!q('.sendBtn').title.startsWith('发送')||editor.value!=='下一条草稿')throw Error('回复完成后输入栏未恢复')
    q('.sendBtn').click()
    await wait()
    const sent=commands.find(c=>c.Action==='send')
    if(!sent||sent.Request.Prompt!=='下一条草稿'||editor.value)throw Error('追问未发出或输入框未清空')
    Object.assign(session,{Status:'进行中',SendID:sent.SendID,Started:Date.now()})
    session.Messages.push({Label:'你',User:true,Body:sent.Request.Prompt})
    await push()
    receiveDelta(21,'继续处理')
    await wait()
    editor.value='停止后保留'
    editor.dispatchEvent(new Event('input',{bubbles:true}))
    await wait()
    q('.sendBtn').click()
    await wait()
    if(commands.filter(c=>c.Action==='stop'&&c.ID===21&&c.SendID===sent.SendID).length!==1)throw Error('停止请求异常')
    Object.assign(session,{Status:'已停止',Partial:'',Activities:[]})
    session.Messages.push({Label:'Codex · 已停止',Body:'已停止',Millis:5000})
    await push()
    if(!q('.sendBtn').title.startsWith('发送')||q('textarea').value!=='停止后保留'||q('.workTrack'))throw Error('停止状态或草稿异常')
    q('.projectNewChat').click()
    await wait()
    if(q('textarea').value||!q('.chatWelcome')||!q('.sendBtn').disabled)throw Error('新会话未切换')
    if(errors.length)throw Error(errors[0])
    document.title='OK'
  }
  check().catch(e=>document.title=e.message)
  </script>`)
  const shot=path.join(dir,table?'table.png':'new.png')
  const result=spawnSync(exe,['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking',
    '--user-data-dir='+path.join(dir,'profile'),'--window-size=1300,900','--virtual-time-budget=3500','--dump-dom',
    '--screenshot='+shot,pathToFileURL(html).href],{encoding:'utf8',windowsHide:true,timeout:30000,maxBuffer:8<<20})
  console.log(shot)
  assert.equal(result.status,0,result.error?.message||result.stderr.slice(-400))
  assert.equal(result.stdout.match(/<title>(.*?)<\/title>/)?.[1],'OK')
}
