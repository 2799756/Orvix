const {test,describe} = require('node:test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const runBrowser = require('node:util').promisify(require('node:child_process').execFile)
const {pathToFileURL} = require('node:url')

const scenarios = {
  singleChat: '窄窗排队、立即补充、失败恢复与停止后保留正文',
  external: '对话外链取消原生新窗口，打开失败后可重试且不阻塞输入',
  nativeCommands: 'Antigravity 原生命令补全、参数透传和重复发送保护',
  completion: '自动验收后显示累计耗时，展开步骤保留原交付和复测结果',
  followSmall: '深色窄窗排队消息回滚、重复点击防护和输入上限提示',
  historySearch: '历史搜索按项目和字段切换，侧栏筛选回焦且保留草稿',
  historySmall: '深色窄窗历史搜索与正文失败恢复',
  copy: '回复复制保留邮件换行和完整代码，右键复制 Markdown 原文',
  clear: '窄窗清空上下文保留历史、输入焦点和分隔线，重复操作不发请求',
  runPS: '窄窗多行 PowerShell 可执行，管理员操作可取消并恢复焦点',
  steer: '引导确认后立即显示新回复，运行和完成时各段独立折叠',
  steerOnlyBefore: '窄窗引导后只有正文时，只有引导前的时长可展开',
  longText: '长列表连续追加时保留首尾内容、混排间距和草稿选区',
  fold: '长代码折叠复用预览，展开后追加内容不丢焦点，历史消息可完整展开',
  new: '聊天浏览器：分片列表逐步更新后仍能停止、保留草稿并新建会话',
  table: '聊天浏览器：完成前逐帧核对表格、链接和末句',
  draft: '聊天浏览器：启动恢复上次会话，跨项目往返和刷新后草稿互不覆盖',
  narrow: '聊天浏览器：深色窄窗编辑长草稿，流式更新和回复完成不抢焦点、不改变选区与滚动位置',
  timeout: '聊天浏览器：空闲超时就地重试，不重复显示诊断或发送请求',
  recall: '聊天浏览器：向上键只回填文字，保留 Fast 和输入焦点',
  anchors: '聊天浏览器：滚动前后锚点预览与首尾圆点对齐',
  probe: '界面巡检：自动发现未登记控件被持续遮挡，忽略短暂遮挡',
}
describe('聊天独立预览',{concurrency:2},()=>{
  const selected=process.env.ORVIX_CHAT_CASES
  for(const key of selected?selected.split(','):Object.keys(scenarios)){
    assert.ok(Object.hasOwn(scenarios,key),'未知聊天场景 '+key)
    test(scenarios[key],()=>checkStream(key))
  }
})

// DOM click() 会绕过遮挡和裁剪，先核对用户能否点到控件。
function reachable(el,label){
  if(!el?.checkVisibility({opacityProperty:true,visibilityProperty:true})||el.disabled)throw Error(label+'不可用')
  const r=el.getBoundingClientRect()
  if(!r.width||!r.height||r.left< -1||r.top< -1||r.right>innerWidth+1||r.bottom>innerHeight+1)throw Error(label+'超出窗口')
  for(const x of [0.25,0.5,0.75]){
    const hit=document.elementFromPoint(r.left+r.width*x,r.top+r.height/2)
    if(!el.contains(hit))throw Error(label+'被遮挡：'+(hit?.className||hit?.tagName))
  }
  return el
}

async function checkEditing(){
  await push()
  const editor=reachable(q('.composerInput'),'消息输入框')
  const text=Array.from({length:50},(_,i)=>'第'+(i+1)+'行，保留正在编辑的文字').join('\n')
  editor.focus()
  editor.value=text
  editor.dispatchEvent(new Event('input',{bubbles:true}))
  await wait()
  await wait()
  const start=text.indexOf('第15行')
  editor.setSelectionRange(start,start+4)
  editor.scrollTop=12*parseFloat(getComputedStyle(editor).lineHeight)
  const top=editor.scrollTop
  if(!top)throw Error('长草稿未产生滚动')
  const verify=step=>{
    const current=reachable(q('.composerInput'),step+'输入框')
    if(current.value!==text)throw Error(step+'草稿被覆盖')
    if(document.activeElement!==current)throw Error(step+'输入焦点丢失')
    if(current.selectionStart!==start||current.selectionEnd!==start+4)throw Error(step+'选区改变')
    if(Math.abs(current.scrollTop-top)>1)throw Error(step+'滚动位置改变')
    reachable(q('.sendBtn'),step+'主按钮')
  }
  receiveDelta(21,'正在检查'+ 'longPath/'.repeat(40))
  await wait()
  verify('流式更新后')
  session.Status='已完成'
  session.Messages.push({Label:'Codex · 回答',Body:'检查完成',Millis:5000})
  await push()
  verify('回复完成后')
  if(!q('.sendBtn').title.startsWith('发送'))throw Error('回复完成后未恢复发送')
}

// 在预览页内执行，使用侧栏和输入框操作，服务端只提供会话快照。
async function checkDraft(){
  const Projects=[{ID:'empty',Name:'空项目'},{ID:'a',Name:'甲项目'},{ID:'b',Name:'乙项目'}]
  const Chats=['a','b'].map((Project,i)=>({...session,ID:31+i,Project,Title:Projects[i+1].Name+'会话',Status:'已完成'}))
  const refresh=async()=>{
    receiveWorkspace(structuredClone({Chats,State:{Projects},Models:[],Selected:32}))
    await wait()
  }
  const verify=(step,name,text)=>{
    const active=q('.sessionItem.active .sessionTitle')?.textContent
    if(active!==name+'会话')throw Error(step+'：预期 '+name+'会话，实际 '+active)
    if(q('textarea')?.value!==text)throw Error(step+'：'+name+'草稿错误')
  }
  const select=async name=>{
    const project=q('.projName[title="'+name+'"]')
    if(project?.ariaExpanded==='false'){project.click();await wait()}
    const row=[...document.querySelectorAll('.sessionRow')].find(r=>r.querySelector('.sessionTitle')?.textContent===name+'会话')
    reachable(row,name+'会话').click()
    await wait()
  }
  const type=async text=>{
    const editor=q('textarea')
    editor.focus()
    editor.value=text
    editor.dispatchEvent(new Event('input',{bubbles:true}))
    await wait()
  }
  await refresh()
  verify('启动恢复','乙项目','')
  await type('乙的未发消息')
  await select('甲项目')
  verify('首次切换','甲项目','')
  await type('甲的未发消息')
  await select('乙项目')
  verify('返回原会话','乙项目','乙的未发消息')
  await refresh()
  verify('收到快照','乙项目','乙的未发消息')
  await select('甲项目')
  verify('再次切换','甲项目','甲的未发消息')
  if(commands.some(c=>c.Action==='send'))throw Error('切换时误发草稿')
}

async function checkStream(scenario) {
  const narrow=['singleChat','historySmall','followSmall','clear','timeout','narrow','steerOnlyBefore','runPS'].includes(scenario)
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
  const inspectUI=(${require("./inspectUI.cjs")})()
  const wait=async()=>{await new Promise(resolve=>setTimeout(resolve,90));inspectUI()}
  const q=selector=>document.querySelector(selector)
  ${reachable}
  const session={ID:21,Project:'p',Title:'流式对话',Lead:'Codex',Status:'进行中',Started:Date.now(),
    SendID:10,Partial:'',Messages:[{User:true,Body:'测试消息',Label:'你'}]}
  async function push(){
    receiveWorkspace({Chats:[structuredClone(session)],State:{Projects:[{ID:'p',Name:'Orvix'}]},Models:[],Selected:21})
    await wait()
  }
  async function check(){
    if (${scenario==='nativeCommands'}) {
      document.head.appendChild(document.createElement('style')).textContent='.suggestMenu{transition:none!important;opacity:1!important;transform:none!important}'
      const candidate=()=>q('.suggestMenu:not(.popUp-leave-active) .suggestRow')
      session.Status='已完成'
      await push()
      const editor=reachable(q('.composerInput'),'输入框')
      const input=async text=>{
        editor.focus()
        editor.value=text
        editor.dispatchEvent(new Event('input',{bubbles:true}))
        await wait()
      }
      const key=key=>editor.dispatchEvent(new KeyboardEvent('keydown',{key,bubbles:true,cancelable:true}))
      await input('/swarm')
      if(q('.suggestRow'))throw Error('Codex 误显示 Swarm')
      session.Lead='Antigravity'
      session.AgyModel='gemini-helium'
      receiveWorkspace({Chats:[structuredClone(session)],State:{Projects:[{ID:'p',Name:'Orvix'}]},AgyCatalog:{Models:['gemini-helium'],DefaultModel:'gemini-helium'},Selected:21})
      await wait()
      for(const name of ['/teamwork','/run-workflow','/swarm']){
        await input(name.slice(0,-1))
        const row=reachable(candidate(),name)
        if(!row.textContent.includes(name))throw Error('候选错误 '+name)
        if(name==='/teamwork')row.click()
        else key(name==='/swarm'?'Enter':'Tab')
        await wait()
        if(editor.value!==name+' '||document.activeElement!==editor||candidate())throw Error('补全失败 '+name)
      }
      if(commands.some(c=>c.Action==='send'))throw Error('补全时误发送')
      const prompt='/swarm 对比 A  B\\n保留参数'
      await input(prompt)
      key('Enter')
      key('Enter')
      await wait()
      const sent=commands.filter(c=>c.Action==='send')
      if(sent.length!==1||sent[0].Request.Prompt!==prompt||!sent[0].Request.NativeCommand)throw Error('原生命令发送异常 '+JSON.stringify(sent)+' '+q('.sendBtn').title)
      session.SendID=sent[0].SendID
      session.Messages.push({User:true,Body:prompt,Label:'你'})
      await push()
      session.Status='失败'
      session.Messages.push({Body:'当前 Antigravity 会话未提供 /swarm',Label:'失败'})
      await push()
      key('ArrowUp')
      await wait()
      if(editor.value!==prompt||document.activeElement!==editor||commands.filter(c=>c.Action==='send').length!==1)throw Error('失败后无法回填原命令')
      document.title='OK'
      return
    }
    if (${scenario==='completion'}) {
      session.Started=Date.now()-1017000
      session.Progress='Codex · 验收未通过，继续处理'
      await push()
      const editor=reachable(q('.composerInput'),'消息输入框')
      editor.focus()
      session.Finish={At:session.Started+1017000,Millis:1017000,Checking:true}
      await push()
      session.Messages.push({Label:'Codex · 回答',Body:'已修复额度解析。\\n\\n---\\n\\n**自动验收续做**\\n\\n专项复测通过。',
        Millis:session.Finish.Millis,At:session.Finish.At,Activities:[{ID:'check',Kind:'stage',Title:'验收未通过，继续处理',Status:'done'}]})
      Object.assign(session,{Status:'已完成',Finish:null})
      await push()
      const canvas=q('.chatCanvas')
      const toggle=reachable(q('.replyToggle'),'累计用时')
      if(!canvas.innerText.includes('工作了 16 分 57 秒')||document.activeElement!==editor)throw Error('累计时长或焦点异常 '+canvas.innerText)
      toggle.click()
      await wait()
      for(const text of ['已修复额度解析','专项复测通过','自动验收续做']){
        if(canvas.innerText.split(text).length!==2)throw Error('交付正文重复或丢失 '+text)
      }
      document.title='OK'
      return
    }
    if (${scenario==='singleChat'}) {
      session.CanSteer=true
      await push()
      const editor=reachable(q('.composerInput'),'输入框')
      editor.value='//usr/local/bin'
      editor.dispatchEvent(new Event('input',{bubbles:true}))
      await wait()
      editor.focus()
      const enter=(ctrlKey=false)=>editor.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',ctrlKey,bubbles:true,cancelable:true}))
      if(q('.followAction'))throw Error('仍显示排队或立即补充按钮')
      reachable(q('.sendBtn'),'停止')
      enter();enter()
      await wait()
      const queued=commands.filter(c=>c.Action==='enqueueFollow')
      if(queued.length!==1||queued[0].Request.Prompt!==editor.value||document.activeElement!==editor)throw Error('排队重复、转义或焦点异常')
      receiveWorkspace({Chats:[structuredClone(session)],State:{Projects:[{ID:'p',Name:'Orvix'}]},Models:[],Selected:21,FailedFollow:queued[0].FollowID})
      await wait()
      if(editor.value!=='//usr/local/bin')throw Error('失败后草稿丢失')
      reachable(editor,'失败后输入框')
      enter(true)
      await wait()
      const sent=commands.find(c=>c.Action==='steer')
      if(!sent||sent.Request.Prompt!==editor.value)throw Error('补充内容异常')
      session.SteerID=sent.FollowID
      await push()
      if(editor.value||document.activeElement!==editor)throw Error('回执未清理或焦点丢失')
      Object.assign(session,{Status:'已停止',CanSteer:false})
      session.Messages.push({Label:'Codex · 已停止',Body:'已停止',InterruptedText:'中断前的**内容**'})
      await push()
      if(q('.interruptedReply strong')?.textContent!=='内容'||commands.some(c=>c.Action==='stop'))throw Error('停止正文或误停异常')
      document.title='OK'
      return
    }
    if (${scenario==='followSmall'}) {
      session.Follows=[{ID:33,Prompt:'排队中的消息',Paused:false}]
      await push()
      let fail
      const original=window.workbenchCommand
      window.workbenchCommand=cmd=>cmd.Action==='cancelFollow'
        ? new Promise((_,reject)=>{fail=reject}) : original(cmd)
      const editor=q('.composerInput')
      const edit=reachable(q('.followRow button'),'移回输入框')
      edit.click();await wait()
      if(!edit.disabled||!q('.followRemove').disabled||editor.value!=='排队中的消息')throw Error('移回期间队列仍可操作')
      fail(Error('队列已更新'));await wait()
      if(edit.disabled||editor.value||!q('.followRow'))throw Error('失败后未恢复输入框和待处理消息')
      const type=async count=>{
        editor.focus()
        editor.value='文'.repeat(count)
        editor.dispatchEvent(new Event('input',{bubbles:true}))
        await wait()
        if(document.activeElement!==editor||editor.value.length!==count)throw Error('输入内容或焦点丢失')
        reachable(q('.sendBtn'),'输入区主按钮')
      }
      await type(3600)
      if(reachable(q('.composerCount'),'剩余字数').textContent.trim()!=='剩余 400')throw Error('剩余字符数错误')
      await type(4000)
      if(q('.composerCount').textContent.trim()!=='已达上限'||editor.maxLength!==4000)throw Error('未正确显示输入上限')
      await type(20)
      if(q('.composerCount')||!edit.disabled)throw Error('缩短正文后输入区状态错误')
      document.title='OK'
      return
    }
    if (${scenario==='historySearch'||scenario==='historySmall'}) {
      let fail = true
      window.fetch = async url => {
        if (!url.startsWith('/api/chat/search')) return new Response('{}')
        if (fail) return new Response('{}',{status:500})
        return new Response(JSON.stringify([{ID:22,Snippet:'Portal 登录页面',User:true}]))
      }
      const Projects = [{ID:'p',Name:'开发工作台'},{ID:'b',Name:'客户端与移动端体验优化项目'}]
      const Chats = ['Portal 登录流程','交互细节检查','Portal 回归记录'].map((Title,i) => ({
        ...session,Title,Project:i?'b':'p',ID:21+i,Status:i===2?'已归档':'已完成',
      }))
      Chats.push({...session,ID:24,Project:':chat',Title:'独立讨论',Status:'已完成'},
        {...session,ID:25,Project:'',Detached:true,Title:'旧目录记录',Status:'已完成'})
      receiveWorkspace({Chats,State:{Projects},Models:[],Selected:21})
      await wait()
      const type = (el,text) => {el.focus();el.value=text;el.dispatchEvent(new Event('input',{bubbles:true}))}
      const key = (el,key) => el.dispatchEvent(new KeyboardEvent('keydown',{key,bubbles:true,cancelable:true}))
      window.requestAnimationFrame=fn=>setTimeout(()=>fn(performance.now()),16)
      window.cancelAnimationFrame=clearTimeout
      const settle = async () => {
        await wait()
        document.querySelectorAll('.filterPopover,.paletteCard,.paletteCard *').forEach(el=>el.getAnimations().forEach(a=>a.finish()))
      }
      type(q('.composerInput'),'待发送的草稿')
      if (!${narrow}) {
        const tree=q('.projectTree')
        tree.style.flex='0 0 135px'
        const trigger=reachable(q('.filterTrigger'),'项目菜单')
        if(q('.searchTrigger')||tree.textContent.includes('旧目录记录')||!tree.textContent.includes('最近对话'))throw Error('项目栏仍有重复搜索或分组异常')
        if(!(q('.projGroup').compareDocumentPosition(q('.standaloneGroup'))&Node.DOCUMENT_POSITION_FOLLOWING))throw Error('最近对话应排在项目之后')
        const openFilter=async()=>{
          trigger.click()
          await settle()
          reachable(q('.keywordFilter'),'按关键词筛选').click()
          await settle()
        }
        if(q('.sessionSearch')||q('.sessionFilters'))throw Error('默认侧栏多占一行')
        trigger.click()
        await settle()
        if(document.activeElement!==q('.filterPopover .checked'))throw Error('项目菜单没有聚焦当前筛选')
        key(document.activeElement,'ArrowDown')
        if(!document.activeElement.textContent.startsWith('活动任务'))throw Error('方向键未移动焦点')
        key(document.activeElement,'ArrowUp')
        if(document.activeElement!==q('.filterPopover .checked'))throw Error('方向键误切换筛选')
        const sort=reachable(q('.filterPopover .projSortSelect'),'项目排序')
        if(sort.options.length!==4)throw Error('排序选项缺失')
        sort.value='name'
        sort.dispatchEvent(new Event('change',{bubbles:true}))
        key(trigger,'Escape')
        await settle()
        if(document.activeElement!==trigger)throw Error('排序未回焦')
        tree.style.removeProperty('flex')
        for(const exit of ['按钮','Esc']){
          await openFilter()
          await wait()
          const input=reachable(q('.sessionSearch input'),'筛选输入框')
          if(document.activeElement!==input)throw Error('搜索未自动聚焦')
          type(input,exit==='按钮'?'交互细节':'没有相关记录')
          await wait()
          if(document.activeElement!==input||q('.composerInput').value!=='待发送的草稿')throw Error('筛选时切走当前会话或输入焦点丢失')
          key(input,'Enter')
          await wait()
          if(document.activeElement!==input)throw Error('搜索焦点丢失')
          if(exit==='按钮')reachable(q('.sessionSearch button'),'关闭搜索').click()
          else key(input,'Escape')
          await wait()
          if(q('.sessionSearch')||document.activeElement!==trigger||q('.composerInput').value!=='待发送的草稿')throw Error('关闭搜索未恢复焦点或草稿')
        }
        await openFilter()
        await wait()
        trigger.focus()
        await wait()
        if(q('.sessionSearch')||document.activeElement!==trigger)throw Error('空搜索离开时未收起')
        trigger.click()
        await settle()
        reachable(q('.filterPopover .projectAdd'),'添加项目')
        reachable([...document.querySelectorAll('.filterPopover button')].find(b=>b.textContent.startsWith('草稿')),'草稿').click()
        await settle()
        if(!trigger.textContent.includes('草稿'))throw Error('草稿未选中')
        reachable(q('.resetFilter'),'返回全部会话').click()
        await settle()
        if(q('.resetFilter')||document.activeElement!==trigger||!trigger.textContent.includes('项目'))throw Error('未一键返回全部会话')
        const archive=reachable(q('.archiveToggle'),'已归档')
        if(q('.projectHead .projectAdd')||trigger.querySelector('circle')||archive.textContent.trim()!=='已归档')throw Error('项目标题多余操作')
        archive.focus()
        archive.click()
        await settle()
        if(!tree.textContent.includes('Portal 回归记录')||q('.projectNewChat')||archive.textContent.trim()!=='返回会话')throw Error('未直接打开归档')
        reachable(archive,'返回会话').click()
        await settle()
        if(q('.composerInput').value!=='待发送的草稿')throw Error('返回会话丢失草稿')
      }
      window.dispatchEvent(new KeyboardEvent('keydown',{key:'k',ctrlKey:true,bubbles:true}))
      await settle()
      const input=reachable(q('.paletteInputRow input'),'历史搜索')
      if(document.activeElement!==input)throw Error('历史搜索焦点丢失')
      const mode = name => reachable([...document.querySelectorAll('.paletteFilters button')].find(b=>b.textContent===name),name).click()
      mode('标题')
      type(input,'Portal')
      await wait()
      if(q('.paletteArchived')?.textContent!=='已归档'||document.querySelectorAll('.paletteRow').length!==2)throw Error('标题或归档状态错误')
      const project=reachable(q('.paletteFilters select'),'项目范围')
      project.value='b'
      project.dispatchEvent(new Event('change',{bubbles:true}))
      await wait()
      if(document.activeElement!==input||document.querySelectorAll('.paletteRow').length!==1)throw Error('切换项目失败')
      mode('正文')
      await wait();await wait();await wait()
      fail=false
      reachable(q('.paletteCard .sideEmpty button'),'重试').click()
      await wait();await wait();await wait()
      if(!reachable(q('.paletteSnippet'),'正文摘要').textContent.includes('登录页面'))throw Error('未恢复正文')
      reachable(q('[aria-label="清空关键词"]'),'清空关键词').click()
      await wait()
      if(input.value||document.activeElement!==input||project.value!=='b')throw Error('清空关键词影响项目范围或焦点')
      key(input,'Escape')
      await wait()
      if(q('.paletteCard')||q('.composerInput').value!=='待发送的草稿')throw Error('退出搜索影响草稿')
      if(innerWidth>820){
        q('.filterTrigger').click()
        await settle()
        q('.keywordFilter').click()
        await settle()
        type(q('.sessionSearch input'),'交互细节')
        await wait()
        reachable(q('.sideTools [aria-label="搜索历史对话"]'),'全局搜索').click()
        await settle()
        mode('标题')
        type(q('.paletteInputRow input'),'旧目录记录')
        await wait()
        const row=reachable(q('.paletteRow'),'历史记录')
        if(!row.textContent.includes('原项目已移除'))throw Error('历史记录缺少来源')
        row.click()
        await wait()
        if(q('.sessionSearch'))throw Error('打开历史会话残留空白筛选框')
        reachable(q('[aria-label="关联到项目"]'),'重新关联')
        if(q('.composerInput')||q('.projectTree').textContent.includes('旧目录记录'))throw Error('已移除项目的历史会话必须只读')
      }
      document.title='OK'
      return
    }
    if (${scenario==='copy'}) {
      // 无头浏览器的虚拟时钟不保证连续绘制 Vue 过渡所需的两帧。
      window.requestAnimationFrame=fn=>setTimeout(()=>fn(performance.now()),16)
      window.cancelAnimationFrame=clearTimeout
      document.head.appendChild(document.createElement('style')).textContent='.contextMenu,.msgHoverBar{transition:none!important}'
      let copied=''
      Object.defineProperty(navigator,'clipboard',{value:{writeText:async text=>{copied=text}}})
      const mail='> Hi Andre,\\n>\\n> **ID** is \`org-123\`.\\n>\\n> Best regards,\\n> Kai'
      session.Status='已完成'
      session.Messages.push({Label:'Codex · 回答',Body:mail})
      await push()
      const copy=async()=>{
        const button=q('.replyTools [aria-label="复制"]')
        button.focus()
        await wait()
        reachable(button,'复制').click()
        await wait()
        return button
      }
      const button=await copy()
      if(copied!=='Hi Andre,\\n\\nID is org-123.\\n\\nBest regards,\\nKai')throw Error('邮件复制异常 '+JSON.stringify(copied))
      const r=button.getBoundingClientRect()
      button.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,clientX:r.left,clientY:r.top}))
      await wait()
      await wait()
      reachable(q('.ctxItem[title="复制 Markdown"]'),'复制 Markdown').click()
      await wait()
      if(copied!==mail||q('.ctxItem'))throw Error('原文复制或菜单关闭异常')
      const code='  a > b && c < d\\n'.repeat(25)+'  end'
      session.Messages[1].Body='~~~js\\n'+code+'\\n~~~'
      await push()
      await copy()
      if(copied!==code)throw Error('折叠代码复制异常')
      document.title='OK'
      return
    }
    if (${scenario==='clear'}) {
      session.Status='已完成'
      session.Messages[0].Context=true
      session.Messages.push({Label:'Codex · 回答',Body:'历史消息会保留在这里。',Context:true})
      await push()
      const editor=reachable(q('.composerInput'),'输入框')
      editor.focus()
      async function clearContext(){
        editor.value='/clear'
        editor.dispatchEvent(new Event('input',{bubbles:true}))
        await wait()
        editor.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}))
        await wait()
      }
      await clearContext()
      if(!commands.some(c=>c.Action==='clearContext'&&c.ID===21&&c.SendID===10))throw Error('清空命令未送达')
      session.Messages.forEach(m=>m.Context=false)
      session.Messages.push({Role:'clear',Label:'上下文已清空',Body:'',Done:true})
      await push()
      reachable(q('[role=separator][aria-label="上下文已清空"]'),'分隔线')
      if(!document.body.innerText.includes('历史消息会保留在这里。')||document.activeElement!==editor||editor.value)throw Error('历史或焦点异常')
      await clearContext()
      if(commands.filter(c=>c.Action==='clearContext').length!==1||commands.some(c=>c.Action==='send'))throw Error('重复发送')
      document.title='OK'
      return
    }
    if (${scenario==='runPS'}) {
      session.Status='已完成'
      const code="Write-Output '你好'\\nGet-Date"
      session.Messages.push({Label:'Codex · 回答',Body:'~~~powershell\\n'+code+'\\n~~~'})
      await push()
      const admin=reachable(q('.codeRunBtn[data-admin]'),'管理员运行')
      reachable(q('.codeCopyBtn'),'复制代码')
      admin.focus()
      admin.click()
      await wait()
      q('#confirmDialog').getAnimations({subtree:true}).forEach(a=>a.finish())
      if(!q('#confirmMessage').textContent.includes(code))throw Error('确认框缺少原文')
      reachable(q('#confirmCancel'),'取消').click()
      await wait()
      const inputs=()=>commands.filter(c=>c.Desktop?.Op==='input')
      if(inputs().length||document.activeElement!==admin)throw Error('取消后执行了命令或焦点丢失')
      reachable(q('.codeRunBtn:not([data-admin])'),'执行').click()
      await wait()
      if(inputs().length!==1||!inputs()[0].Desktop.Line.includes('Get-Date'))throw Error('没有提交完整脚本')
      document.title='OK'
      return
    }
    if (${scenario==='timeout'}) {
      session.Status='超时'
      session.Diagnosis='任务因空闲超时停止。'
      session.Messages.push({Label:'Codex · 超时',Body:'连续 15 分钟无活动，任务已停止'})
      await push()
      if(q('.diagnosisBar'))throw Error('重复显示超时诊断')
      const retry=reachable(q('.idleTimeout button'),'重试')
      retry.click()
      retry.click()
      await wait()
      const sends=commands.filter(c=>c.Action==='send')
      if(sends.length!==1||sends[0].Request.Prompt!=='测试消息')throw Error('重试请求异常')
      if(document.activeElement!==q('.composerInput'))throw Error('重试后焦点未恢复')
      document.title='OK'
      return
    }
    if (${scenario.startsWith('steer')}) {
      const onlyBefore=${scenario==='steerOnlyBefore'}
      const start=session.Started-182000
      session.Started=start
      session.Messages[0].At=start
      session.Messages[0].Body='检查对话功能'
      session.CanSteer=true
      session.Activities=[{ID:'a',Kind:'commentary',Detail:'检查已有功能',StartedAt:start+1000,Status:'done'}]
      await push()
      const old=onlyBefore?'已检查输入框。':'旧回复'.repeat(1500)
      receiveDelta(21,old)
      await wait()
      const editor=reachable(q('.composerInput'),'输入框')
      editor.focus()
      editor.value='只看当前项目'
      editor.dispatchEvent(new Event('input',{bubbles:true}))
      await wait()
      editor.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',ctrlKey:true,bubbles:true,cancelable:true}))
      await wait()
      const cmd=commands.find(c=>c.Action==='steer')
      if(!cmd)throw Error('未发送引导')
      session.SteerID=cmd.FollowID
      session.Messages.push({User:true,Steer:true,Label:'你',Body:cmd.Request.Prompt,At:start+156000})
      session.Partial=old
      session.PartialBefore=2
      await push()
      receiveDelta(21,'接着检查。')
      await wait()
      const canvas=q('.chatCanvas')
      reachable(q('.steerBadge'),'确认后引导')
      if(!canvas.innerText.includes(old+'接着检查。')||canvas.innerText.indexOf('接着检查。')>canvas.innerText.indexOf('只看当前项目'))throw Error('原回复续写位置异常')
      session.Messages[1].BeforeReply=old+'接着检查。'
      session.Partial=''
      session.PartialBefore=0
      session.Activities.push({ID:'b',Kind:onlyBefore?'reply':'commentary',Detail:'核对当前项目',StartedAt:start+160000,Status:'done'})
      await push()
      receiveDelta(21,'继续检查输入框和附件。')
      await wait()
      reachable(q('.steerBadge'),'引导')
      if(!canvas.innerText.includes('继续检查')||canvas.innerText.split(old).length!==2||editor.value||document.activeElement!==editor)throw Error('追加后正文或焦点异常')
      const toggle=async i=>{
        const button=canvas.querySelectorAll('.replyToggle')[i]
        button.scrollIntoView({block:'center'})
        await wait()
        reachable(button,'分段按钮').click()
        await wait()
      }
      const verify=(a,b)=>{
        if(canvas.innerText.includes('检查已有功能')!==a||canvas.innerText.includes('核对当前项目')!==b)throw Error('分段联动')
      }
      if(!onlyBefore)await toggle(1)
      verify(true,false)
      await toggle(0)
      verify(false,false)
      session.Status='已完成'
      session.Messages.push({Label:'Codex',Body:'继续检查输入框和附件。',Activities:session.Activities,At:start+182000})
      session.Activities=[]
      await push()
      verify(false,false)
      if(canvas.innerText.split(old).length!==2)throw Error('完成后旧回复缺失或重复')
      if(onlyBefore){
        if(canvas.querySelectorAll('.replyToggle').length!==1)throw Error('纯正文不应展示空按钮')
        await toggle(0)
        verify(true,false)
        document.title='OK'
        return
      }
      await toggle(1)
      verify(false,true)
      await toggle(0)
      verify(true,true)
      await toggle(1)
      verify(true,false)
      document.title='OK'
      return
    }
    if (${scenario==='fold'}) {
      await push()
      const rows=Array.from({length:1000},(_,i)=>JSON.stringify({i,text:'<test>'}))
      const first='~~~json\\n'+rows.slice(0,18).join('\\n')
      receiveDelta(21,first)
      await wait()
      const height=q('.codeBlock').offsetHeight
      receiveDelta(21,'\\n'+rows.slice(18).join('\\n'))
      await wait()
      const preview=q('.codeBlock code')
      if(!q('.isCollapsed')||preview.textContent!==rows.slice(0,18).join('\\n'))throw Error('折叠时渲染了完整代码')
      if(q('.codeBlock').offsetHeight<height-2)throw Error('折叠高度突降')
      receiveDelta(21,'\\n{}')
      await wait()
      const raw=rows.join('\\n')+'\\n{}'
      if(!preview.isConnected||q('.codeCopyBtn').dataset.copyCode!==raw||q('.codeToggleBtn').dataset.toggleCode!=='1001')throw Error('预览重建或复制内容、行数过期')
      const button=reachable(q('.codeToggleBtn'),'展开代码')
      button.focus()
      button.click()
      receiveDelta(21,'!\\n~~~')
      await wait()
      if(document.activeElement!==button||q('.isCollapsed')||q('.codeBlock code').textContent!==raw+'!')throw Error('展开状态或内容丢失')
      button.click()
      await wait()
      if(!q('.isCollapsed')||q('.codeBlock code').textContent.includes('{}!'))throw Error('未释放长代码')
      session.Status='已完成'
      session.Messages.push({Label:'Codex · 回答',Body:'~~~json\\n'+raw+'!\\n~~~',Millis:5000})
      await push()
      reachable(q('.codeToggleBtn'),'历史代码').click()
      if(q('.codeBlock code').textContent!==raw+'!'||q('.codeBlock test'))throw Error('历史代码展开异常')
      q('.codeToggleBtn').click()
      if(q('.codeBlock code').textContent!==preview.textContent)throw Error('历史预览异常')
      document.title='OK'
      return
    }
    if (${scenario==='recall'}) {
      session.Status='已完成'
      session.Model='demo'
      session.Profile='Codex'
      receiveWorkspace({Chats:[session],State:{Projects:[{ID:'p',Name:'Orvix'}]},CLIDefaults:{Codex:{Fast:true}},
        Models:[{Model:'demo',ServiceTiers:[{ID:'priority'}]}],Selected:21})
      await wait()
      if(!q('.modelFastIcon'))throw Error('未开启 Fast')
      const editor=reachable(q('.composerInput'),'输入框')
      editor.focus()
      editor.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowUp',bubbles:true,cancelable:true}))
      await wait()
      if(editor.value!=='测试消息'||document.activeElement!==editor||!q('.modelFastIcon'))throw Error('回填文字、焦点或 Fast 异常')
      document.title='OK'
      return
    }
    if (${scenario==='anchors'}) {
      session.Messages=Array.from({length:35},(_,i)=>({User:true,Label:'你',Body:'问题 '+(i+1)+'，请检查长文本换行后的位置。'.repeat(4)}))
      await push()
      const rail=q('.turnRail')
      if(rail.scrollHeight<=rail.clientHeight)throw Error('未产生锚点滚动')
      for(const dot of [rail.lastElementChild,rail.firstElementChild]){
        rail.scrollTop=dot.offsetTop
        const r=reachable(dot,'锚点').getBoundingClientRect()
        dot.focus({preventScroll:true})
        await wait()
        const p=dot.querySelector('.turnPreview').getBoundingClientRect()
        if(!p.width||p.right>r.left||p.left<0||p.top<0||p.bottom>innerHeight||
          Math.abs(p.top+p.height/2-r.top-r.height/2)>1)throw Error('预览未对齐 '+p.top+' / '+r.top)
      }
      document.title='OK'
      return
    }
    if (${scenario==='probe'}) {
      const host=document.createElement('dialog')
      document.body.append(host)
      host.innerHTML='<button>临时操作</button><div style="position:absolute;inset:0"></div>'
      host.showModal()
      const cover=host.lastElementChild
      inspectUI()
      cover.hidden=true
      inspectUI()
      cover.hidden=false
      inspectUI()
      let found=false
      try{inspectUI()}catch(e){found=e.message.includes('临时操作被遮挡')}
      if(!found)throw Error('未检出透明遮挡')
      host.remove()
      document.title='OK'
      return
    }
    if (${narrow}) {
      await (${checkEditing})()
      document.title='OK'
      return
    }
    if (${scenario==='draft'}) {
      await (${checkDraft})()
      document.title='OK'
      return
    }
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
    if (${scenario==='longText'}) {
      editor.focus()
      editor.setSelectionRange(1,3)
      const lines=Array.from({length:350},(_,i)=>'- 第'+i+'条 **性能分析** 这里是一段测试文本，检查输出与渲染速度。')
      receiveDelta(21,lines.join('\\n'))
      await wait()
      const first=body().querySelector('li')
      for(let i=1;i<=10;i++){
        receiveDelta(21,'追加')
        await wait()
        const items=body().querySelectorAll('li')
        if(!first || first!==items[0])throw Error('未变化的列表项被重建')
        if(items.length!==350 || !items[0].textContent.startsWith('第0条') || !items[349].textContent.endsWith('。'+'追加'.repeat(i)))throw Error('长列表内容丢失')
        if(items[0].querySelectorAll('.mdGap').length!==2)throw Error('混排间距异常')
        if(document.activeElement!==editor || editor.selectionStart!==1 || editor.selectionEnd!==3 || editor.value!=='下一条草稿')throw Error('输入被打断')
      }
      if(errors.length)throw Error(errors[0])
      document.title='OK'
      return
    }
    if (${scenario==='external'}) {
      receiveDelta(21,'[外部链接](https://example.org/a?x=1&y=2#here)')
      await wait()
      const link=reachable(body().querySelector('a[target="_blank"]'),'对话外链')
      const opens=[]
      window.fetch=async (url,opts)=>{
        if(url!=='/api/browser/action')return new Response('{}')
        const req=JSON.parse(opts.body)
        if(req.op!=='openExternal')return new Response('{}')
        opens.push(req.url)
        return opens.length===1?new Response('{}',{status:500}):new Promise(()=>{})
      }
      for(const type of ['click','auxclick']){
        const event=new MouseEvent(type,{button:type==='click'?0:1,bubbles:true,cancelable:true})
        let cancelled=false
        link.addEventListener(type,e=>{cancelled=e.defaultPrevented;e.preventDefault()},{once:true})
        link.dispatchEvent(event)
        if(!cancelled)throw Error('未拦截原生新窗口 '+type)
        await wait()
      }
      editor.focus()
      if(opens.length!==2||opens.some(url=>url!=='https://example.org/a?x=1&y=2#here')||
        document.activeElement!==editor||editor.value!=='下一条草稿')throw Error('外链重试或草稿焦点异常')
      document.title='OK'
      return
    }
    if (${scenario==='table'}) {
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
    reachable(q('.sendBtn'),'发送').click()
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
    reachable(q('.sendBtn'),'停止').click()
    await wait()
    if(commands.filter(c=>c.Action==='stop'&&c.ID===21&&c.SendID===sent.SendID).length!==1)throw Error('停止请求异常')
    Object.assign(session,{Status:'已停止',Partial:'',Activities:[]})
    session.Messages.push({Label:'Codex · 已停止',Body:'已停止',Millis:5000})
    await push()
    if(!q('.sendBtn').title.startsWith('发送')||q('textarea').value!=='停止后保留'||q('.workTrack'))throw Error('停止状态或草稿异常')
    reachable(q('.projectNewChat'),'新建会话').click()
    await wait()
    if(q('textarea').value||!q('.chatWelcome')||!q('.sendBtn').disabled)throw Error('新会话未切换')
    if(errors.length)throw Error(errors[0])
    document.title='OK'
  }
  check().catch(e=>document.title=e.message)
  </script>`)
  const shot=path.join(dir,scenario+'.png')
  const result=await runBrowser(exe,['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking',
    '--user-data-dir='+path.join(dir,'profile'),...(narrow?['--force-dark-mode','--window-size=570,660']:['--window-size=1300,900']),'--virtual-time-budget='+(scenario==='historySearch'?5500:3500),'--dump-dom',
    '--screenshot='+shot,pathToFileURL(html).href],{encoding:'utf8',windowsHide:true,timeout:30000,maxBuffer:8<<20})
  if(scenario!=='probe')console.log(shot)
  assert.equal(result.stdout.match(/<title>(.*?)<\/title>/)?.[1],'OK')
}
