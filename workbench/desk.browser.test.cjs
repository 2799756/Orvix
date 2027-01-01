const {test}=require('node:test')
const assert=require('node:assert/strict')
const fs=require('node:fs')
const path=require('node:path')
const os=require('node:os')
const {spawn}=require('node:child_process')

// 使用独立浏览器配置和模拟工作台，不连接真实账号、项目或模型。
test('工作台分屏、引用、暂存和批注浏览器走查',async()=>{
  const exe=[process.env.PROGRAMFILES,process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(root=>['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p=>path.join(root,p))).find(p=>fs.existsSync(p))
  assert.ok(exe,'未找到 Chrome 或 Edge')
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'orvix-check-'))
  for(const ext of ['js','css'])fs.copyFileSync(path.join(__dirname,'assets/ui.'+ext),path.join(dir,'ui.'+ext))
  const html=path.join(dir,'preview.html')
  const defaults=require('esbuild').buildSync({stdin:{contents:"import {defaultGlobalSettings} from './settings';window.previewSettings=defaultGlobalSettings()",resolveDir:__dirname},bundle:true,write:false,format:'iife',minify:true}).outputFiles[0].text
  fs.writeFileSync(path.join(dir,'defaults.js'),defaults)
  fs.writeFileSync(html,`<!doctype html><meta charset="utf-8"><link rel="stylesheet" href="ui.css"><div id="app"></div>
  <script src="defaults.js"></script><script>
  let sends=[],commands=[],fileLists=0
  if(location.hash==='#paneSend')window.previewSettings.agent.permissions={Antigravity:'review'}
  const logo='data:image/png;base64,${fs.readFileSync(path.join(__dirname,'assets/mascot.png')).toString('base64')}'
  if(location.hash==='#shortTerminal'){
    window.framesSent=[]
    window.WebSocket=class {
      static OPEN=1
      readyState=1
      constructor(){window.ptySocket=this;setTimeout(()=>this.onopen?.(),5)}
      send(frame){
        const f=JSON.parse(frame)
        framesSent.push(f)
        if(f.Project){
          this.onmessage({data:JSON.stringify({shell:f.Shell})})
          this.onmessage({data:new TextEncoder().encode('\\x1b[32mOrvix\\x1b[0m 中文 '+f.Slot+' > ').buffer})
        }
      }
      close(){}
    }
  }
  window.__orvixShell=true
  window.chrome=window.chrome||{}
  window.chrome.webview={postMessage(){}}
  window.EventSource=class {constructor(){setTimeout(()=>this.onopen?.(),1)} addEventListener(){} close(){}}
  let automations=[
    {ID:1,Project:'p',Name:'每日代码巡检',Prompt:'检查改动',Lead:'Codex',Frequency:'weekdays',Clock:'09:00',Next:Date.now()+3600000,Last:Date.now()-86000000,Session:1,Write:false,Paused:false},
    {ID:2,Project:'p',Name:'汇总测试报告',Prompt:'汇总测试结果',Lead:'Claude Code',Frequency:'weekly',Weekday:5,Clock:'18:00',Paused:true,Write:true},
    {ID:3,Project:'q',Name:'检查依赖版本',Prompt:'检查依赖',Lead:'Codex',Frequency:'daily',Clock:'11:00',Next:Date.now()+7200000,Error:'项目已移除或目录不可用',Write:false,Paused:false}
  ]
  const stashes=new Map(),promptReads=[]
  const sample=document.createElement('canvas')
  sample.width=840;sample.height=390
  const ctx=sample.getContext('2d')
  ctx.fillStyle='#f3f5f9';ctx.fillRect(0,0,840,390)
  ctx.fillStyle='#263957';ctx.font='bold 24px sans-serif';ctx.fillText('服务概览',40,60)
  for(let i=0;i<3;i++){ctx.fillStyle='white';ctx.fillRect(40+i*260,100,240,226);ctx.fillStyle='#243652';ctx.fillText(['前端工作台','业务接口','消息服务'][i],64+i*260,152);ctx.fillStyle='#2073db';ctx.fillRect(64+i*260,239,120,46);ctx.fillStyle='white';ctx.fillText('启动',98+i*260,270)}
  const singleChild=location.hash==='#childrenSingle'
  const idleChildren=location.hash==='#childrenIdle'
  const worker='12345678-abcd-4321-abcd-123456789abc'
  window.fetch=async(url,opt={})=>{
    if(location.hash.startsWith('#projectEnv')){
      if(url==='/api/projects/p')return Response.json({project:{id:'p',name:'Orvix',dir:'D:/demo',env:'PORT=1',tasks:[
        {id:'one',name:'预览',command:'preview'},{id:'two',name:'构建',command:''}
      ]}})
      if(url.startsWith('/api/projects/env-file?'))return Response.json({files:[
        {name:'.env',entries:[{key:'PORT',value:'2'},{key:'API_TOKEN',value:'example'}]},
        {name:'.env.local',entries:[{key:'TEST_LONG_NAME_'.repeat(5),value:'x'}]}
      ]})
      if(url==='/api/projects/save'){
        window.savedDemo=JSON.parse(opt.body).project
        return Response.json({ok:true})
      }
    }
    if(url==='/api/frame') (window.frameOps??=[]).push(JSON.parse(opt.body))
    if(url==='/api/quit'){
      if(opt.method!=='POST'||JSON.parse(opt.body).confirm!==true)throw Error('无效退出请求')
      window.quitRequests=(window.quitRequests||0)+1
      return new Response(JSON.stringify({error:'主进程未能退出'}),{status:400})
    }
    if(String(url).startsWith('/api/codex-children?'))return new Response(JSON.stringify(!String(url).includes('session=1&')?[]:[{ID:worker,Role:'paste',Status:'进行中',Steps:[{At:new Date().toISOString(),Title:'发送消息',Detail:'已核对粘贴行为'}]}]))
    if(String(url).startsWith('/api/agy-children?'))return new Response(JSON.stringify(singleChild?[{ID:worker,Role:'SVG Illustrator',Status:'进行中'}]:[
      {ID:worker,Role:'检查工作区目录',Model:'gemini-4-hydrogen-high',Status:'已完成',Steps:url.endsWith(worker)?[
        {At:'2026-12-26T10:59:40Z',Title:'主代理派发',Detail:'检查工作区根目录，列出文件和子目录。'},
        {At:'2026-12-26T10:59:42Z',Title:'运行命令',Detail:'Get-ChildItem -Force'},
        {At:'2026-12-26T10:59:46Z',Title:'工具结果',Detail:'目录为空，退出码 0'},
        {At:'2026-12-26T10:59:54Z',Title:'发送消息',Detail:'已检查工作区根目录，未发现文件或子目录。'},
      ]:null},{ID:'second',Role:'复核巡检结果',Model:'gemini-helium',Status:idleChildren?'已完成':'进行中',Steps:[]}
    ]))
    if(url==='/api/local-update'){
      if(opt.method!=='POST'||JSON.parse(opt.body).confirm!==true)throw Error('无效更新请求')
      window.updateRequests=(window.updateRequests||0)+1
      if(window.updateRequests===1)return new Response(JSON.stringify({error:'没有新的本地编译版本'}),{status:400})
      return new Response(JSON.stringify({started:true}))
    }
    if(url==='/api/remote/workspaces'&&location.hash.startsWith('#handoff')){
      const q=JSON.parse(opt.body)
      if(q.action!=='list'){if(q.action==='push')window.pushed=q;window.lastMove=q;return new Response(JSON.stringify({message:'已迁移',id:'9'}))}
      return new Response(JSON.stringify({linked:true,self:'pc',hosts:[
        {ID:'pc',Name:'Studio PC',Online:true},
        {ID:'linux',Name:'Linux 01',Worker:true,Online:true,Projects:[{Name:'个人博客',ID:'blog',Chats:[
          {ID:'7',Title:'开发登录功能',Status:'运行中',Version:'2'},
          {ID:'8',Title:'优化数据库查询和页面加载速度',Status:'已完成',Version:'3'}]}]},
        {ID:'office',Name:'办公室电脑',Online:false}
      ]}))
    }
    if(url==='/api/remote/account'){
      const q=JSON.parse(opt.body)
      if(q.action.startsWith('tail')){
        if(q.action==='tailStart')window.tailState=location.hash==='#remoteSettingsTailError'
          ?{enabled:true,failed:true,status:'请在 Tailscale 管理台开启 MagicDNS 和 HTTPS 证书'}
          :{enabled:true,login:true,status:'等待登录授权'}
        if(q.action==='tailLogin')window.tailState={enabled:true,status:'在线',origin:'https://studio-pc.example.ts.net:17838'}
        if(q.action==='tailStop')window.tailState=null
        return new Response(JSON.stringify(window.tailState||{enabled:false}))
      }
      if(q.action==='phoneInvite')return new Response(JSON.stringify({link:'https://orvix.example.com/connect/phone#one-time-browser-test'}))
      if(q.action==='devices')return new Response(JSON.stringify({self:'pc',devices:[{ID:'linux',Name:'Linux 01',Online:true,Worker:true},{ID:'pc',Name:'Studio PC',Online:true},{ID:'office',Name:'Office',Online:false}]}))
      if(q.action==='connect')window.linkedAccount={linked:true,status:'在线',name:q.name,user:q.user,origin:q.origin}
      if(q.action==='disconnect')window.linkedAccount=null
      return new Response(JSON.stringify(window.linkedAccount||{name:'Studio PC'}))
    }
    if(url==='/api/remote'){
      const body=JSON.parse(opt.body)
      const {action}=body
      if(action==='discover'){
        const port=body.port||17836
        return new Response(JSON.stringify({routes:[
          {mode:'lan',origin:'https://192.168.1.24:'+port,label:'WLAN · 192.168.1.24'},
          {mode:'tailscale',origin:'https://pc.example.ts.net',label:'Tailscale · MagicDNS'}
        ]}))
      }
      if(action==='services')return new Response(JSON.stringify([{id:'svc',name:'预览服务'}]))
      const qr=location.hash==='#remoteSettingsStart'||location.hash==='#remoteSettingsQR'||location.hash==='#remoteSettingsDark'
      if(!window.__remoteMock){
        window.__remoteMock=qr
          ? {enabled:false,paired:false,mode:'lan',origin:'',port:17836,project:'p',projects:['p'],remember:true,fingerprint:'',code:'',invite:''}
          : {enabled:true,paired:false,mode:'lan',origin:'https://192.168.1.24:17836',port:17836,project:'p',projects:['p','q'],remember:true,fingerprint:'',code:'192837',invite:''}
      }
      if(action==='start'){
        window.__remoteMock={
          enabled:true,paired:false,mode:body.mode,origin:body.origin,port:body.port,
          project:body.project,projects:body.projects,remember:body.remember,grants:body.grants,
          fingerprint:body.mode==='lan'?'3A:91:F0:88:2C:7E:11:4D:B9:0A:55:E2:44:7C:81:99':'',
          code:'',pin:'12345678',invite:'demo-test-invitation'
        }
        return new Response(JSON.stringify(window.__remoteMock))
      }
      if(action==='transfer')window.__remoteMock={...window.__remoteMock,pin:'12345678'}
      if(action==='cancel')window.__remoteMock={...window.__remoteMock,pin:'',code:''}
      if(action==='approve'){
        window.__remoteMock={...window.__remoteMock,code:'',paired:true}
      }
      if(action==='stop'){
        window.__remoteMock={...window.__remoteMock,enabled:false,paired:false,code:'',fingerprint:'',invite:''}
      }
      if(action==='revoke'){
        window.__remoteMock={...window.__remoteMock,paired:false,code:'',invite:''}
      }
      return new Response(JSON.stringify({...window.__remoteMock,invite:action==='invite'?'demo-test-invitation':''}))
    }
    if(url==='/api/automations'){
      if(opt.body){
        const {Op,Task}=JSON.parse(opt.body)
        if(Op==='inspect'&&Task.Inspection&&Task.Frequency==='manual'&&Task.Write&&Task.Model==='m-fast'&&Task.FastTier==='priority'&&Task.Effort==='high'){
          automations.unshift({...Task,ID:4,Session:1,Last:Date.now()})
        }else if(Op==='save')automations=automations.map(t=>t.ID===Task.ID?Task:t)
        else throw Error('意外操作')
      }
      return new Response(JSON.stringify(automations))
    }
    if(url.startsWith('/api/chat/refs?'))return new Response('[2]')
    if(url.startsWith('/api/chat/attachment?')){
      const q=new URLSearchParams(url.split('?')[1])
      if(opt.body){
        const ID='upload-'+((window.uploads??=[]).push(opt.body)-1)
        return new Response(JSON.stringify({Name:q.get('name'),Size:opt.body.size,ID}))
      }
      return new Response(window.uploads[Number(q.get('id').split('-')[1])])
    }
    if(url.startsWith('/api/chat/history?')){
      window.historyReads=(window.historyReads||0)+1
      const before=Number(new URLSearchParams(url.split('?')[1]).get('before'))
      const Start=Math.max(0,before-60)
      const Messages=Array.from({length:before-Start},(_,i)=>({Context:true,Label:'Codex',Body:Start+i===1?'早期记录':'第 '+(Start+i+1)+' 条消息'}))
      return new Response(JSON.stringify({Start,Total:125,Key:'sample',Messages}))
    }
    if(url.startsWith('/api/files/read?'))return new Response(JSON.stringify({Path:'main.go',Size:1500,Lines:90,Content:Array.from({length:90},(_,i)=>'// line '+(i+1)).join('\\n')}))
    if(url==='/api/settings'){
      if(opt.method==='POST')window.previewSettings=JSON.parse(opt.body)
      return new Response(JSON.stringify({settings:window.previewSettings}))
    }
    if(url.startsWith('/api/files/list?')){
      fileLists++
      return new Response(JSON.stringify(url.includes('&path=src') ? [{Name:'app.go',Path:'src/app.go'}] : [{Name:'src',Path:'src',IsDir:true},{Name:'main.go',Path:'main.go'}]))
    }
    let v={}
    if(url==='/api/command')commands.push(JSON.parse(opt.body))
    if(url==='/api/command' && JSON.parse(opt.body).Action==='openAgyChild')window.openWorker(JSON.parse(opt.body))
    if(url==='/api/command' && JSON.parse(opt.body).Action==='send')sends.push(opt.body)
    if(url.startsWith('/api/prompts')){
      const q=new URLSearchParams(url.split('?')[1])
      const p=q.get('project'),id=q.get('id'),list=stashes.get(p)||[]
      if(opt.method==='POST'){
        if(id)stashes.set(p,list.filter(x=>x.ID!==id))
        else stashes.set(p,[{...JSON.parse(opt.body),ID:'x',Count:0,At:Date.now()},...list])
        v=stashes.get(p)
      }else{
        if(!id)promptReads.push(p)
        v=id?list.find(x=>x.ID===id):list
      }
    }
    if(url==='/api/browser/action')v={dataUrl:sample.toDataURL(),url:'http://localhost:5173'}
    return new Response(JSON.stringify(v))
  }
  window.addEventListener('error',e=>{document.title='ERROR '+e.message})
  </script><script src="ui.js"></script><script>
  const inspectUI=(${require("./inspectUI.cjs")})()
  const wait=async()=>{await new Promise(resolve=>setTimeout(resolve,110));inspectUI()}
  const $=s=>document.querySelector(s)
  const click=async name=>{
    const b=[...document.querySelectorAll('button')].find(el=>(el.getAttribute('aria-label')===name||el.textContent.trim()===name)&&!el.disabled&&el.getClientRects().length)
    if(!b)throw Error('缺少按钮 '+name)
    b.click();await wait()
  }
  const input=(el,v)=>{el.value=v;el.dispatchEvent(new Event('input',{bubbles:true}))}
  async function check(){
    const Chats=['登录页交互','检查服务启动','校验权限','整理接口文档'].map((Title,i)=>({Title,Partial:'',ID:i+1,SendID:10+i,Project:'p',Lead:'Codex',Status:['已完成','进行中','待确认','失败'][i],Model:'gpt-5',Messages:[{User:true,Body:Title},{Label:'Codex',Body:['已调整登录页表单，等待验收。','正在检查前端启动命令和后端健康检查。','需要你确认操作。','服务启动失败。'][i]}]}))
    if(location.hash.startsWith('#browserLayout'))Chats[0].Stats=[{Agent:'Codex',ContextSize:258400,ContextUsed:56192,
      ContextParts:{Tools:14000,BuiltinTools:8000,OrvixTools:6000,Chat:7500,System:900,Attachments:0}}]
    if(location.hash.startsWith('#claudeChild'))Object.assign(Chats[0],{Lead:'Claude Code',Status:'进行中',Started:Date.now()-600000,LastActivityAt:Date.now()-480000,
      ClaudeChildren:[{ID:'toolu_a',Role:'paste',Status:'进行中',Model:'sonnet',Steps:[{At:new Date().toISOString(),Title:'回复',Detail:'已核对粘贴行为'}]}]})
    if(location.hash.startsWith('#codexChild'))Object.assign(Chats[0],{Native:true,Status:'进行中',Started:Date.now()-600000,LastActivityAt:Date.now()-480000})
    if(location.hash==='#collapse')Chats[0].Pinned=Chats[1].Pinned=true
    if(location.hash==='#collapse')Chats.push({...Chats[0],ID:5,Project:':chat',Title:'独立对话'})
    if(location.hash.startsWith('#children')){
      if(!singleChild)Chats.push({ID:7,ParentID:1,Project:'p',Title:'审查项目配置',SubTask:'审查项目配置',Lead:'Codex',Model:'gpt-5',Status:idleChildren?'已完成':'进行中',Messages:[]})
      window.openWorker=cmd=>{
        if(cmd.ID!==1)throw Error('主对话归属错误')
        const first=cmd.Text===worker
        Chats.push({ID:first?5:6,ParentID:1,AgyChild:cmd.Text,AgyModel:'gemini-4-hydrogen',Project:'p',Title:first?'检查工作区目录':'复核巡检结果',Lead:'Antigravity',Status:'已完成',Native:true,Messages:[]})
        window.receiveWorkspace({Chats:[...Chats],AgyCatalog:{Models:['gemini-helium','gemini-4-hydrogen'],DefaultModel:'gemini-helium'},State:{Projects:[{ID:'p',Name:'Orvix'}]},Selected:1})
      }
      Object.assign(Chats[0],{Title:'工作区巡检',Lead:'Antigravity',Native:true,Model:'gemini-helium',Messages:[
        {User:true,Body:'让 Gemini Hydrogen 检查一下工作区。'},
        {Label:'Antigravity',Body:'**Gemini Hydrogen (High)**（[\x60'+worker+'\x60](conversation://'+worker+')）已完成巡检。\\n\\n**工作区根目录**：\x60C:/Users/Test/AppData/Roaming/Orvix/chat-workspaces/123456789\x60 为空。'}
      ]})
    }
    if(location.hash==='#chatDocs'){
      Chats[0].Project=':chat'
      Chats[0].Messages[1].Body='[下载最新版 PPT](./输出/技术 汇报.pptx)\\n\\n[查看最新版 PDF](./输出/技术 汇报.pdf)'
    }
    if(location.hash.startsWith('#htmlDemo'))Chats[0].Messages[1].Body='已完成交互原型。 **[打开完整交互演示](D:/repo/build/demo.html)**'
    if(location.hash==='#fileLine')Chats[0].Messages[1].Body='请检查 [启动入口](main.go:42:3)。'
    if(location.hash==='#linkMenu')Object.assign(Chats[0].Messages[1],{Body:'请查看 [登录页预览](https://example.com/login?lang=zh&theme=light#form)。',Context:true})
    // 手机在桌面启动后发起一轮，最新发送编号领先桌面本地计数器。
    if(location.hash==='#sendReply')Object.assign(Chats[0],{Lead:'Antigravity',AgyModel:'gemini-helium',AgyEffort:'high',SendID:Date.now()+120000})
    if(location.hash==='#searchReply'){
      Chats[0].Lead='Antigravity'
      Chats[0].Messages[1]={Label:'Antigravity',Millis:118000,At:Date.now(),
        Activities:['"fxtransit" us nova','fxtransit nova 测评 线路','"3折云" site:nodeseek.com'].map((q,i)=>({
          ID:'search'+i,Kind:'search',Title:JSON.stringify(q)+' on Web',Status:'done',Millis:4500})),
        Body:'这是 NodeSeek 社区上的二手 VPS 转让帖。\\n\\n产品与价格\\n\\n- 商家：FxTransit\\n- 套餐：US NOVA\\n\\n### 风险与口碑\\n\\n- 核实 **流量周期** 和 **续费金额**。'}
    }
    if(location.hash==='#attachmentLink'){
      window.uploads=[new Blob([Uint8Array.of(0xd6,0xd0,0xce,0xc4)]),new Blob([Uint8Array.of(255,254,45,78,135,101)])]
      Chats[0].Messages=[
        {Label:'你',User:true,Body:'检查两个文件',UploadedFiles:[{Name:'100.txt',ID:'upload-0',Size:4},{Name:'200.txt',ID:'upload-1',Size:6}]},
        {Label:'Codex',Body:'已读取 \x60100.txt\x60 和 \x60200.txt\x60。'}
      ]
    }
    if(location.hash==='#sentImages')Chats[0].Messages=[
      {User:true,Body:'这是纯文字消息',ImageIDs:[]},
      {User:true,Body:'',ImageIDs:['a','b','c','d','e']},
      {User:true,Body:'搜一下这个',ImageIDs:['f']}
    ]
    if(location.hash==='#verification'){
      Chats[0].Verification=Chats[0].Messages[1].Verification={Status:'failed',Command:'go test .',ExitCode:1}
      Chats[1].Verification=Chats[0].Verification
    }
    if(location.hash==='#referenceSend')Object.assign(Chats[1],{Messages:null,HistoryKey:'sample',HistoryCount:125})
    if(location.hash==='#referenceLive')Chats[1].Messages=null
    if(location.hash.startsWith('#attachment')||location.hash==='#reference'||location.hash==='#referenceBody'){
      Chats[1].Messages=[
        {Label:'你',User:true,Context:true,Body:'检查服务启动 DEMO_PASSWORD=FAKE_ONLY Authorization: Bearer fake_token'},
        {Label:'Codex',Context:true,Done:true,Body:'正在检查前端启动命令和后端健康检查。\\n\\n## 检查结果\\n\\n| 服务 | 状态 |\\n| --- | --- |\\n| 前端 | **正常** |\\n\\n<img src=x onerror=alert(1)>'},
        {Label:'Orvix',Maintenance:true,User:true,Body:'内部维护信息'},
        {Label:'权限审批',Body:'待审批信息'}
      ]
    }
    if(location.hash.startsWith('#historyFind'))Object.assign(Chats[0],{Messages:[],HistoryKey:'sample',HistoryCount:125})
    if(location.hash==='#typography'){
      const Activities=[{ID:'note',Kind:'commentary',Status:'done',Detail:'正在核对配置和启动日志。'}]
      Chats[0].Messages=[
        {User:true,Body:'检查一下工作台的启动情况。'},
        {Label:'Codex',Millis:12500,At:Date.now(),Body:'已检查 **工作台** 和本地服务。\\n\\n- 正文字号 **14px**\\n- 行高 **1.7 倍**\\n- **\`正文\`** 和 **\`14px\`**\\n\\n| 项目 | 状态 |\\n| --- | --- |\\n| 工作台 | 正常 |\\n| 本地服务 | 正常 |',Activities},
        {Role:'subtask-sync',Label:'子线程同步',Body:'已验证窄窗口下的消息换行。',Subtasks:[5]},
        {Label:'Antigravity',Millis:4300,Body:'已收到，连接正常。'},
        {Label:'Antigravity',Millis:7100,Body:'收到，响应正常。有具体任务直接发我即可。'},
      ]
      Chats.push({ID:5,ParentID:1,Project:'p',Lead:'Codex',SubTask:'检查窄窗口',Title:'检查窄窗口',Status:'进行中',
        Messages:[{Label:'Codex',Body:'已检查侧栏和正文区域。',Activities}],Partial:'正在检查长代码的横向滚动。'})
    }
    if(['#permission','#models','#paneSend'].includes(location.hash)){
      Object.assign(Chats[1],{Lead:'Antigravity',AgyModel:'gemini-helium',Status:location.hash==='#paneSend'?'失败':'进行中'})
      Chats[1].Messages[1].Label='Antigravity'
    }
    window.receiveWorkspace({Chats,InstanceReady:location.hash.startsWith('#hub'),AgyCatalog:{Models:['gemini-helium','gemini-4-hydrogen'],DefaultModel:'gemini-helium'},State:{Projects:[{ID:'p',Name:'Orvix'}]},Models:(location.hash.startsWith('#automation')||location.hash.startsWith('#sideChat'))?[{Model:'gpt-5'},{Model:'m-fast',ServiceTiers:[{ID:'priority'}],SupportedReasoningEfforts:[{ReasoningEffort:'high'}]}]:[{Model:'gpt-5',InputModalities:location.hash==='#uploadSwitch'?['text']:['text','image']}],Selected:1})
    await wait();document.querySelectorAll('.brandLogo img').forEach(i=>i.src=logo)
    if(location.hash==='#geminiHY'||location.hash==='#geminiPreview'){
      const field=$('.composerInput')
      let sent
      window.workbenchCommand=async cmd=>{if(cmd.Action==='send')sent=cmd.Request}
      field.focus()
      for(const text of ['不要调用 Gemini HY','讨论一下调用 Gemini HY 是否可行','「调用 Gemini HY」','调用 Gemini HY 能办到吗']){
        input(field,text);await wait()
        if($('.collaboratorPill'))throw Error('误派 '+text)
      }
      const prompt='你调用gemini hy模型。随便发个消息'
      input(field,prompt);await wait()
      if(!$('.collaboratorPill')?.innerText.toLowerCase().includes('hydrogen'))throw Error('未识别 Gemini HY')
      const close=$('.collaboratorPillClose'),box=close.getBoundingClientRect()
      if(document.activeElement!==field||!close.contains(document.elementFromPoint(box.x+box.width/2,box.y+box.height/2)))throw Error('模型点名遮挡或失焦')
      if(location.hash==='#geminiPreview')return
      $('.collaboratorPillClose').click();await wait()
      if($('.collaboratorPill')||document.activeElement!==field)throw Error('取消后焦点错误')
      input(field,'');await wait()
      input(field,'调用 Gemini H 测试');await wait()
      $('.sendBtn')?.click();await wait()
      if(sent||!field.value)throw Error('歧义时误发')
      const catalog=async Models=>{
        window.receiveWorkspace({Chats,Selected:1,Models:[{Model:'gpt-5'}],AgyCatalog:{Models},State:{Projects:[{ID:'p',Name:'Orvix'}]}})
        await wait()
      }
      await catalog(['gemini-neon-high','gemini-flash-high'])
      input(field,prompt);await wait()
      $('.sendBtn')?.click();await wait()
      if(sent||field.value!==prompt)throw Error('多个 High 型号时未保留草稿')
      await catalog(['gemini-neon-high'])
      if(!$('.collaboratorPill [title="gemini-neon-high"]'))throw Error('未匹配唯一 High 型号')
      await catalog(['gemini-neon-high','gemini-4-hydrogen'])
      if(!$('.collaboratorPill [title="gemini-4-hydrogen"]'))throw Error('HY 应优先匹配 Hydrogen')
      input(field,prompt);await wait()
      $('.sendBtn').click();await wait()
      if(sent?.Helper!=='Antigravity'||sent.AgyModel!=='gemini-4-hydrogen'||sent.AgyEffort||sent.Prompt!==prompt||sent.Second)throw Error('发送模型错误 '+JSON.stringify(sent))
      return
    }
    if(location.hash.startsWith('#peerCodex')){
      Chats[0].Profile='Codex'
      window.receiveWorkspace({Chats,Selected:1,State:{Projects:[{ID:'p',Name:'Orvix'}]},InstanceReady:true,
        Configs:[{Name:'Codex'},{Name:'Codex4'}],Models:[{Model:'gpt-5'}],
        Catalogs:{Codex4:{Models:[{Model:'other'},{Model:'gemini-4-neon'}]}}})
      await wait()
      const composer=$('.composerInput')
      if($('[aria-label="添加本轮协作者"],.collaboratorPill'))throw Error('默认输入栏出现协作控件')
      composer.focus()
      input(composer,'@Codex4:Gemini 4 Neon 检查');await wait()
      if(!$('.collaboratorPill')?.innerText.includes('Codex4')||document.activeElement!==composer)throw Error('点名未生效或丢失焦点')
      if($('.collaboratorPill select')||!$('.collaboratorPill [title="gemini-4-neon"]')||document.querySelectorAll('.collaboratorPill').length!==1)throw Error('模型匹配错误或重复派发')
      $('.collaboratorPillClose').click();await wait()
      if($('.collaboratorPill')||document.activeElement!==composer)throw Error('移除子代理失败')
      input(composer,'');await wait()
      input(composer,'你给codex4 派个活');await wait()
      if(!$('.collaboratorPill')?.innerText.includes('Codex4'))throw Error('未自动识别目标账号')
      const el=$('.collaboratorPillClose'),r=el.getBoundingClientRect()
      if(r.width<16||r.left<0||r.right>innerWidth||!el.contains(document.elementFromPoint(r.x+r.width/2,r.y+r.height/2)))throw Error('取消点名按钮被遮挡')
      input(composer,'@Codex4:Gemini 4 Neon 检查');await wait()
      let sent
      window.workbenchCommand=async cmd=>{if(cmd.Action==='send')sent=cmd.Request}
      $('.sendBtn').click();await wait()
      if(sent?.Helper!=='Codex'||sent.Second||sent.Profile!=='Codex'||sent.PeerProfile!=='Codex4'||sent.PeerModel!=='gemini-4-neon'||sent.Model!=='gpt-5')throw Error('主子线程模型或账号不匹配 '+JSON.stringify(sent))
      if($('.collaboratorPill')||document.activeElement!==composer)throw Error('发送后未清除点名或恢复焦点')
      return
    }
    if(location.hash.startsWith('#sideChat')){
      const original=window.fetch, requests=[]
      window.fetch=async(url,opt)=>{
        if(url!=='/api/chat/side')return original(url,opt)
        const req=JSON.parse(opt.body)
        requests.push(req)
        if(req.Question==='等待')return new Promise((_,reject)=>opt.signal.addEventListener('abort',()=>reject(Error('取消'))))
        if(req.Question==='失败')throw Error('模拟失败')
        return new Response(JSON.stringify({Answer:'**结论** '+requests.length}))
      }
      const field=()=>$('.sideChat textarea')
      if($('.topBtn[aria-label="侧聊"]'))throw Error('顶部工具栏出现侧聊入口')
      input($('.composerInput'),'已有草稿')
      const selectWord=async (menu,word='登录页')=>{
        const body=$('.msgItem.isAgent .mdBody'),node=body.querySelector('p')?.firstChild||body.firstChild
        const i=node.textContent.indexOf(word)
        const range=new Range()
        range.setStart(node,i);range.setEnd(node,i+word.length)
        getSelection().removeAllRanges();getSelection().addRange(range)
        const rect=range.getBoundingClientRect()
        body.dispatchEvent(new MouseEvent(menu?'contextmenu':'click',{bubbles:true,cancelable:true,clientX:rect.left,clientY:rect.top}))
        await wait()
        const button=menu?[...document.querySelectorAll('.ctxItem')].find(b=>b.innerText.includes('侧聊提问')):$('.sideAsk:popover-open')
        if(!button)throw Error('未显示选词提问')
        const b=button.getBoundingClientRect()
        if(!button.contains(document.elementFromPoint(b.x+b.width/2,b.y+b.height/2)))throw Error('提问被遮挡')
        button.click();await wait()
        if($('.sideQuote span')?.textContent!==word)throw Error('选词引用异常')
      }
      await selectWord(false)
      const panel=$('.sideChat')
      if(!panel.querySelector('.sideHistory .sideQuote')||panel.scrollWidth>panel.clientWidth+1||panel.scrollHeight>panel.clientHeight+1)throw Error('侧聊空态或布局异常')
      if(panel.getBoundingClientRect().bottom-panel.querySelector('footer').getBoundingClientRect().bottom>18)throw Error('首轮输入框未归底')
      if(panel.querySelector('.sideQuote button:not([aria-label="移除引用"])')||field().value||document.activeElement!==field())throw Error('引用操作或初始焦点异常')
      input(field(),'保留问题')
      const r=field().getBoundingClientRect()
      if(document.elementFromPoint(r.x+12,r.y+12)!==field()||document.activeElement!==field())throw Error('侧聊输入框遮挡或失焦')
      const modelTrigger=$('.sideModelTrigger')
      modelTrigger.click();await wait()
      const menu=$('.sideModelMenu:popover-open')
      if(!menu)throw Error('侧聊模型菜单未打开')
      const tr=modelTrigger.getBoundingClientRect(), mr=menu.getBoundingClientRect()
      if(mr.left<7||mr.right>innerWidth-7||mr.top<7||mr.bottom>innerHeight-7)throw Error('侧聊模型菜单越界')
      if(Math.abs(mr.left-Math.max(8,Math.min(tr.left,innerWidth-mr.width-8)))>2)throw Error('侧聊模型菜单未对齐按钮')
      if(!menu.contains(document.elementFromPoint(mr.x+20,mr.y+16)))throw Error('侧聊模型菜单被遮挡')
      if(!menu.querySelector('.sideModelFollow .sideModelOptionMeta')?.textContent?.trim())throw Error('跟随主对话缺少当前模型提示')
      document.activeElement.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowDown',bubbles:true,cancelable:true}))
      await wait()
      if(document.activeElement?.dataset?.model!=='gpt-5')throw Error('侧聊模型键盘导航异常')
      document.activeElement.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}))
      await wait();await wait()
      if($('.sideModelMenu')||modelTrigger.getAttribute('aria-expanded')!=='false'||!$('.sideChat')||document.activeElement!==modelTrigger)throw Error('Esc 关闭侧聊模型菜单异常')
      modelTrigger.click();await wait()
      $('.sideModelMenu [data-model="m-fast"]').click();await wait();await wait()
      if($('.sideModelMenu')||document.activeElement!==field())throw Error('选择侧聊模型后未收起或恢复输入焦点')
      const remove=$('.sideQuote button')
      if(panel.querySelector('header').textContent.trim()!=='侧聊'||$('.sideQuote strong')||remove.textContent!=='移除')throw Error('侧聊标题或移除按钮未精简')
      remove.focus();await wait();await Promise.all(remove.getAnimations().map(a=>a.finished))
      if(getComputedStyle(remove).opacity!=='1'||reachable('.sideQuote button')!==remove)throw Error('键盘无法移除引用')
      await click('移除引用')
      if($('.sideQuote')||field().value!=='保留问题'||document.activeElement!==field())throw Error('移除引用影响焦点或草稿')
      await click('收起侧聊')
      await selectWord(true)
      if(requests.length)throw Error('选词意外发送')
      if(field().value!=='保留问题')throw Error('选词覆盖草稿')
      if(document.activeElement!==field())throw Error('侧聊焦点')
      const send=async text=>{input(field(),text);await wait();$('.sideChat footer > button').click();await wait()}
      await send('为什么？')
      if(requests[0].Model!=='m-fast'||!requests[0].Question.includes('登录页')||!requests[0].Question.includes('为什么？')||$('.sideQuote'))throw Error('侧聊未携带选词')
      await send('再解释一下')
      if($('.sideQuestion blockquote')?.textContent!=='登录页'||$('.sideStart')||Object.keys(requests[1].History[0]).length!==2)throw Error('侧聊引用排版或历史字段错误')
      if(requests[1].ID!==1||requests[1].History[0].Answer!=='**结论** 1'||sends.length)throw Error('上下文隔离')
      const bottomTrigger=$('.sideModelTrigger')
      bottomTrigger.click();await wait()
      const upMenu=$('.sideModelMenu:popover-open')
      if(!upMenu)throw Error('归底后侧聊模型菜单未打开')
      const br=bottomTrigger.getBoundingClientRect(), ur=upMenu.getBoundingClientRect()
      if(ur.bottom>br.top||ur.top<7||ur.left<7||ur.right>innerWidth-7)throw Error('归底后侧聊模型菜单未向上展开或越界')
      document.activeElement.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}))
      await wait();await wait()
      if($('.sideModelMenu')||bottomTrigger.getAttribute('aria-expanded')!=='false'||!$('.sideChat')||document.activeElement!==bottomTrigger)throw Error('归底后 Esc 收起模型菜单异常')
      await send('失败')
      if(field().value!=='失败'||!$('.sideChat [role=alert]'))throw Error('拒发恢复')
      await send('等待')
      $('.sideChat footer > button').click();await wait()
      if(field().value!=='等待')throw Error('取消恢复')
      await click('收起侧聊')
      if(document.activeElement!==$('.composerInput'))throw Error('收起侧聊未恢复焦点')
      await selectWord(false)
      if(field().value!=='等待'||$('.composerInput').value!=='已有草稿')throw Error('草稿串话')
      await click('收起侧聊')
      await selectWord(false,'表单')
      if(field().value||$('.sideHistory article'))throw Error('新引用继承了其他侧聊')
      await send('单独追问')
      if(requests.at(-1).History.length||!requests.at(-1).Question.includes('表单'))throw Error('新引用请求串话')
      if($('.sideChat header select, .sideQuestion blockquote button'))throw Error('侧聊仍有历史或原文跳转入口')
      await click('收起侧聊')
      await selectWord(false)
      if(field().value!=='等待'||document.querySelectorAll('.sideHistory article').length!==2||document.activeElement!==field())throw Error('重选引用未恢复草稿和回答')
      await click('带回主输入框')
      if(!$('.composerInput').value.startsWith('已有草稿')||!$('.composerInput').value.includes('**结论** 1')||sends.length||document.activeElement!==$('.composerInput'))throw Error('带回失败')
      return
    }
    if(location.hash==='#verification'){
      if($('.testResult')||!$('.sessionItem.active .sessionDone'))throw Error('完成状态异常')
      const done=$('.sessionItem.active .sessionDone')
      const model=$('.sessionItem.active .sessionModel')
      if(!model?.offsetWidth||done.offsetWidth)throw Error('已读会话应只显示模型图标')
      const dot=$('.sessionDot[data-status="进行中"]')
      const running=dot.closest('.sessionRow')
      if(running.querySelector('.sessionTitle').offsetLeft!==done.closest('.sessionRow').querySelector('.sessionTitle').offsetLeft)throw Error('会话状态挤动标题')
      $('.replyToggle').click();await wait()
      if(!$('.testResult')?.textContent.includes('go test .'))throw Error('缺少失败记录')
      $('.replyToggle').click();await wait()
      if($('.testResult'))throw Error('未收起失败记录')
      const rows=document.querySelectorAll('.sessionRow')
      rows[1].click();await wait()
      if(!rows[1].closest('.active')||$('.testResult'))throw Error('进行中会话底部残留失败提示')
      rows[0].click();await wait()
      return
    }
    if(location.hash==='#browserEmpty'){
      window.receiveBrowserState({chatId:1,open:true,tabs:[]})
      await wait()
      const label=$('.browserTabEmptyLabel').getBoundingClientRect()
      const collapse=$('.browserCollapse').getBoundingClientRect()
      if($('.browserNewTabBtn')||label.right>collapse.left)throw Error('空态应只显示标题和收起按钮')
      $('.browserCollapse').click();await wait()
      if($('.browserPane'))throw Error('浏览器未收起')
      $('.browserToggle').click();await wait()
      if(!$('.browserUrlInput')||$('.browserNewTabBtn'))throw Error('浏览器重新打开后未恢复空态')
      return
    }
    if(location.hash.startsWith('#browserLayout')){
      let layout
      window.chrome.webview.postMessage=raw=>{
        const m=JSON.parse(raw)
        if(m.op==='browserLayout')layout=m
      }
      window.receiveBrowserState({chatId:1,open:true,activeTabId:'page',tabs:[{id:'page',title:'打印预览',url:'http://localhost:3000/report'}]})
      await wait()
      const pane=$('.browserPane'),view=$('.browserViewport')
      const checkLayout=()=>{
        const r=view.getBoundingClientRect(),px=v=>Math.round(v*devicePixelRatio)
        if(!layout?.visible||layout.left!==px(r.left)||layout.right!==px(r.right)||layout.top!==px(r.top)||layout.bottom!==px(r.bottom))throw Error('网页区域与面板不一致')
        if(layout.clientWidth!==px(innerWidth)||layout.clientHeight!==px(innerHeight))throw Error('缺少客户区尺寸')
      }
      checkLayout()
      const chip=$('.ctxMiniChip')
      chip.focus();chip.click();await wait()
      const dialog=$('.contextDialog[open]')
      if(layout.visible||!layout.paneOpen)throw Error('上下文弹窗未暂隐原生网页 '+JSON.stringify(layout))
      if(!dialog?.contains(document.activeElement))throw Error('上下文弹窗未聚焦 '+document.activeElement.className)
      dialog.querySelector('button').click();await wait()
      if($('.contextDialog')||document.activeElement!==chip)throw Error('关闭上下文后焦点未恢复')
      checkLayout()
      if($('.browserNewTabBtn').getBoundingClientRect().left-$('.browserTab').getBoundingClientRect().right>10)throw Error('新建按钮未紧跟标签')
      pane.style.right='36px';await wait();checkLayout()
      pane.style.right='';await wait();checkLayout()
      window.dispatchEvent(new Event('pagehide'));await wait()
      if(layout.visible)throw Error('页面离开时原生窗口残留')
      window.dispatchEvent(new Event('pageshow'));await wait();checkLayout()
      // 在预览页按实际发送的物理坐标标出原生窗口，便于截图核对遮挡。
      const marker=document.createElement('div'),css=v=>v/devicePixelRatio+'px'
      Object.assign(marker.style,{position:'fixed',left:css(layout.left),top:css(layout.top),
        width:css(layout.right-layout.left),height:css(layout.bottom-layout.top),display:'grid',placeItems:'center',
        background:'#e9f2ff',color:'#235cac',boxShadow:'inset 0 0 0 1px #4786da',pointerEvents:'none'})
      marker.textContent='WebView2 显示范围（模拟）'
      document.body.append(marker)
      return
    }
    if(location.hash.startsWith('#browserChats')){
      const show=id=>window.receiveBrowserState({chatId:id,open:true,activeTabId:'own',tabs:[
        {id:'public',public:true,title:'公共文档',url:'http://localhost:8080'},
        {id:'own',title:Chats[id-1].Title,url:'about:blank'}
      ]})
      const select=async id=>{
        const row=[...document.querySelectorAll('.sessionRow')].find(r=>r.innerText.includes(Chats[id-1].Title))
        row.click();await wait()
        if($('.browserPane'))throw Error('切换时残留旧页面')
        show(id);show(3-id);await wait()
        if(!$('.browserTab.active')?.innerText.includes(Chats[id-1].Title)||!$('.browserTab[title^="公共标签"]'))throw Error('后台状态覆盖前台或公共页缺失')
      }
      show(1);await wait()
      await select(2);await select(1)
      window.receiveBrowserState({chatId:1,open:false,tabs:[]});await wait()
      if($('.browserPane'))throw Error('关闭最后一个标签后面板仍展开')
      show(1);await wait()
      const originalFetch=window.fetch
      let attempts=0,focus=0,confirmed=false
      const lost=location.hash==='#browserChatsLost'
      const delay=lost?1650:location.hash==='#browserChatsSmall'?1200:20
      window.chrome.webview.postMessage=raw=>{
        const m=JSON.parse(raw)
        if(m.op==='browserFocus'&&m.chatId===1){
          focus++
          if(!lost)setTimeout(()=>{confirmed=true;show(1)},delay)
        }
      }
      window.fetch=(url,opt)=>{
        if(url!=='/api/browser/action')return originalFetch(url,opt)
        const q=JSON.parse(opt.body)
        if(lost&&q.op==='focusChat'&&q.chatId===1&&q.focusSeq>0){
          confirmed=true
          return Promise.resolve(new Response(JSON.stringify({chatId:1})))
        }
        if(q.op!=='newTab'||q.chatId!==1)throw Error('标签请求归属异常')
        if(++attempts===1)return Promise.resolve(new Response(JSON.stringify({error:'当前对话已切换'}),{status:400}))
        if(!confirmed)throw Error('未等到对话同步就重试')
        return Promise.resolve(new Response(JSON.stringify({chatId:1,open:true,activeTabId:'new',tabs:[
          {id:'own',title:Chats[0].Title,url:'about:blank'},
          {id:'new',public:true,title:'新标签页',url:'about:blank'}
        ]})))
      }
      const add=$('.browserNewTabBtn')
      add.focus();add.click()
      await new Promise(resolve=>setTimeout(resolve,delay))
      await wait()
      const bar=$('.browserTabBar'),right=bar.getBoundingClientRect().right-parseFloat(getComputedStyle(bar).paddingRight)
      const collapse=$('.browserCollapse').getBoundingClientRect()
      if(Math.abs(collapse.right-right)>1||collapse.left<add.getBoundingClientRect().right)throw Error('收起按钮未靠右或与新建按钮重叠')
      if(focus!==1||attempts!==2||$('.browserNotice.warn')||!$('.browserTab.active')?.innerText.includes('新标签页')||document.activeElement!==add)
        throw Error('重新聚焦后未恢复标签或按钮焦点')
      return
    }
    if(location.hash==='#linkMenu'){
      const link=$('.msgItem a[href]'),rect=link.getBoundingClientRect()
      let copied
      Object.defineProperty(navigator,'clipboard',{value:{writeText:async text=>{copied=text}}})
      const menu=async(x,y)=>{
        link.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,clientX:x,clientY:y}))
        await wait()
        const box=$('.contextMenu').getBoundingClientRect()
        if(box.right>innerWidth||box.bottom>innerHeight||$('.ctxItem').innerText.trim()!=='复制链接')throw Error('链接菜单位置或首项异常')
      }
      await menu(innerWidth-2,innerHeight-2)
      await click('复制链接')
      if(copied!=='https://example.com/login?lang=zh&theme=light#form')throw Error('复制网址不完整')
      await menu(rect.right,rect.bottom)
      return
    }
    if(/^#(codex|claude)Child/.test(location.hash)){
      await wait()
      if(!$('.idleWarning')?.textContent.includes('8 分钟'))throw Error('主线程停滞提示缺失')
      const row=reachable('.childRow')
      if(!row.innerText.includes('paste'))throw Error('子线程入口缺失')
      if(location.hash.startsWith('#claudeChild')&&!row.querySelector('[data-agent="Claude Code"]'))throw Error('子线程身份错误')
      row.click();await wait()
      if(!reachable('.childProgress').innerText.includes('已核对粘贴行为'))throw Error('进度缺失')
      reachable('.childProgress button').click();await wait()
      if($('.childProgress')||document.activeElement!==row)throw Error('关闭后焦点未恢复')
      const sessions=document.querySelectorAll('.sessionItem .sessionRow')
      sessions[1].click();await wait()
      if($('.childRow')||$('.idleWarning'))throw Error('切换会话残留子线程或停滞提示')
      sessions[0].click();await wait()
      reachable('.childRow')
      if(!$('.idleWarning'))throw Error('切回会话后缺少停滞提示')
      window.receiveDelta(1,'正在回复')
      await wait()
      if($('.idleWarning'))throw Error('恢复进展后提示未消失')
      reachable('.childRow').click();await wait()
      if(location.hash.startsWith('#claudeChild')){
        const updated=Chats.map(c=>c.ID===1?{...c,LastActivityAt:Date.now(),ClaudeChildren:[{...c.ClaudeChildren[0],Status:'已完成'}]}:c)
        window.receiveWorkspace({Chats:updated,Selected:1,State:{Projects:[{ID:'p',Name:'Orvix'}]}})
        await wait()
        if(!reachable('.childRow').innerText.includes('已完成')||!$('.childProgress'))throw Error('完成时状态未更新或进展面板关闭')
      }
      return
    }
    if(location.hash.startsWith('#children')){
      const link=$('[data-conversation]')
      if(link?.textContent!=='查看过程'||$('.chatCanvas').innerText.includes(worker))throw Error('子代理链接异常')
      const main=$('.chatMainColumn'),width=main.offsetWidth
      if($('.subtaskTopBtn')||!$('.childList'))throw Error('子代理栏应直接显示')
      const list=$('[aria-label="子代理列表"]'),rect=list.getBoundingClientRect()
      if(main.offsetWidth!==width||rect.right>innerWidth||rect.left<0||rect.bottom>innerHeight||rect.height>=main.offsetHeight)throw Error('子代理栏挤压主屏或超出窗口')
      main.dispatchEvent(new PointerEvent('pointerdown',{bubbles:true}));await wait()
      if(!$('.childList'))throw Error('操作主对话不应隐藏子代理列表')
      const rows=document.querySelectorAll('.childRow')
      const canvas=$('.chatCanvas').getBoundingClientRect(),first=rows[0].getBoundingClientRect()
      const last=rows[rows.length-1].getBoundingClientRect(),body=main.getBoundingClientRect()
      if(body.right-last.right>42||last.right>body.right)throw Error('子代理入口未靠右')
      if(last.bottom>$('.chatCanvas .isUser').getBoundingClientRect().top&&first.left<canvas.right)throw Error('列表挡住首条消息')
      if(body.width>=canvas.width+280&&(first.left<canvas.right||list.firstElementChild.getBoundingClientRect().top>body.top+16))throw Error('宽屏子代理入口未放在正文右上侧')
      if(singleChild){
        const composer=$('.composerInput')
        composer.focus()
        composer.value='找 GPT 商量一下';composer.dispatchEvent(new Event('input',{bubbles:true}));await wait()
        if(!$('.collaboratorPill')?.innerText.includes('Codex')||document.activeElement!==composer)throw Error('GPT 别名未识别或丢失焦点')
        composer.value='';composer.dispatchEvent(new Event('input',{bubbles:true}));await wait()
        if($('.collaboratorPill'))throw Error('清空草稿后仍有协作者')
        const mention=value=>{composer.value=value;composer.dispatchEvent(new Event('input',{bubbles:true}))}
        mention('@Codex 检查');await wait()
        if(!$('.collaboratorPill')?.innerText.includes('Codex')||document.activeElement!==composer)throw Error('点名后未聚焦')
        $('.collaboratorPillClose').click();await wait()
        if($('.collaboratorPill'))throw Error('移除协作者失败')
        mention('');mention('@Codex 检查');await wait()
        if(!$('.composerLeft .collaboratorPill')||$('.collaboratorNote'))throw Error('协作者未收进工具栏')
        document.documentElement.dataset.theme='dark'
        await new Promise(resolve=>setTimeout(resolve,220))
        if(rows.length!==1||!rows[0].innerText.includes('SVG Illustrator')||!rows[0].title.includes('执行中'))throw Error('单个子代理显示错误')
        return
      }
      if(rows.length!==3||!rows[0].querySelector('[data-agent="Antigravity"] svg')||!rows[0].title.includes('已完成')||!rows[2].querySelector('[data-agent="Codex"] svg')||!rows[2].title.includes(idleChildren?'已完成':'执行中'))throw Error('子代理列表身份或状态错误')
      if($('.sessionSubtasksBadge,.sessionItem .subtaskLiveDot'))throw Error('侧栏不应显示子代理信息')
      if(rows[0].querySelector('.agentIcon').innerHTML===rows[2].querySelector('.agentIcon').innerHTML)throw Error('不同代理图标相同')
      if(idleChildren||location.hash==='#childrenList')return
      rows[2].click();await wait()
      if($('.subtaskDrawerHead')||!$('.childBar [aria-label="收起子线程"]'))throw Error('子代理分屏重复标题或缺少操作')
      if(!rows[2].matches('[aria-pressed=true]')||!rows[2].checkVisibility())throw Error('分屏后无法直接切换')
      $('.childRow').click();await wait();await wait()
      if(!rows[0].matches('[aria-pressed=true]')||list.offsetHeight>40)throw Error('未切换到单行任务标签')
      if(!$('.subtaskOriginBadge')||!$('.subtaskDrawer .composerInput'))throw Error('缺少委派消息或输入框 '+document.body.innerText.slice(-180))
      if(document.activeElement!==$('.subtaskDrawer .composerInput'))throw Error('子代理输入框未聚焦')
      $('.subtaskDrawer .replyToggle').click();await wait()
      $('.subtaskDrawer .workSteps summary').click();await wait()
      $('.subtaskDrawer .workStep summary').click();await wait()
      if(!$('.subtaskDrawer .chatScroll').innerText.includes('退出码 0'))throw Error('缺少工具输出')
      const bar=$('.childBar'),drawer=$('.subtaskDrawer')
      if(bar.getBoundingClientRect().bottom>drawer.getBoundingClientRect().top+1)throw Error('子代理栏遮挡分屏')
      if(innerWidth<680&&main.checkVisibility({visibilityProperty:true}))throw Error('窄屏下主对话仍可聚焦')
      const input=$('.subtaskDrawer .composerInput')
      input.value='还检查了隐藏文件吗？';input.dispatchEvent(new Event('input',{bubbles:true}))
      await wait()
      const jump=$('[aria-label="切换子代理"]')
      jump.selectedIndex=2;jump.dispatchEvent(new Event('change',{bubbles:true}));await wait();await wait()
      if(!rows[1].matches('[aria-pressed=true]'))throw Error('下拉选择未切换子代理')
      if($('.subtaskDrawer .composerInput').value)throw Error('草稿串到了另一子代理')
      $('[aria-label="收起子线程"]').click();await wait()
      if(!main.checkVisibility({visibilityProperty:true})||document.activeElement!==main.querySelector('.composerInput'))throw Error('关闭后未恢复主对话焦点')
      $('[data-conversation]').click();await wait()
      if($('.subtaskDrawer .composerInput').value!=='还检查了隐藏文件吗？')throw Error('子代理草稿丢失')
      $('.subtaskDrawer .composerInput').dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}));await wait()
      const sent=JSON.parse(sends.at(-1))
      window.receiveWorkspace({Chats:Chats.map(c=>c.ID!==5?c:{...c,SendID:sent.SendID,Messages:[{User:true,Body:sent.Request.Prompt},{Label:'Antigravity',Millis:2400,Body:'检查了。命令带有 **-Force** 参数，隐藏文件也会显示。'}]}),ProcessedSend:sent.SendID,Selected:1,State:{Projects:[{ID:'p',Name:'Orvix'}]},AgyCatalog:{Models:['gemini-helium','gemini-4-hydrogen'],DefaultModel:'gemini-helium'}})
      await wait()
      if(!$('.subtaskDrawer .chatScroll').innerText.includes('隐藏文件也会显示'))throw Error('子代理回复缺失')
      if(sent.ID!==5||!sent.KeepSelection||sent.Request.AgyModel!=='gemini-4-hydrogen'||sent.Request.Write||sent.Request.Prompt!=='还检查了隐藏文件吗？')throw Error('发送目标错误')
      if($('.subtaskDrawer .chatScroll').scrollWidth>$('.subtaskDrawer .chatScroll').clientWidth)throw Error('子代理面板溢出')
      return
    }
    if(document.querySelector('[aria-label="Agent 收件箱"]'))throw Error('仍有收件箱入口')
    if(location.hash==='#attachmentLink'){
      for(const name of ['100.txt','200.txt']){
        const link=$('[data-project-file="'+name+'"]')
        if(!link)throw Error('缺少回复链接 '+name)
        link.focus();link.click();await wait()
        if($('.resourcePreview pre')?.textContent!=='中文')throw Error('附件定位或编码错误 '+name)
        $('.resourcePreview').close();await wait()
      }
      await click('编辑重发')
      if(!$('.attachStrip')?.textContent.includes('100.txt')||!$('.attachStrip')?.textContent.includes('200.txt'))throw Error('编辑未恢复附件')
      return
    }
    if(location.hash==='#sentImages'){
      const [text,images,mixed]=document.querySelectorAll('.msgItem.isUser')
      if(!text.querySelector('.userBubble')||text.querySelector('.sentImages')||images.querySelector('.userBubble'))throw Error('Unexpected bubble')
      const strip=mixed.querySelector(':scope > .sentImages').getBoundingClientRect()
      const bubble=mixed.querySelector(':scope > .userBubble').getBoundingClientRect()
      if(strip.bottom>=bubble.top||Math.abs(strip.right-bubble.right)>1||images.querySelectorAll('.attachThumb').length!==5)throw Error('Image layout')
      await Promise.all([...document.querySelectorAll('.sentImages img')].map((img,i)=>{img.src=i%2?logo:sample.toDataURL();return img.decode()}))
      return
    }
    if(location.hash==='#typography'){
      $('.chatCanvas .replyToggle[aria-expanded="false"]')?.click()
      $('.subtaskSyncJump').click();await wait()
      $('.subtaskDrawer .replyToggle[aria-expanded="false"]')?.click();await wait()
      const selectors=['.chatCanvas .workNote p','.chatCanvas .mdTable th','.chatCanvas .mdTable td','.subtaskSyncBody p','.subtaskDrawer .workNote p','.subtaskDrawer .isAgent > .mdBody p']
      if(document.querySelectorAll('.subtaskDrawer .isAgent > .mdBody p').length!==2)throw Error('子线程历史或实时回复缺失')
      for(const size of ['sm','lg','md']){
        document.documentElement.dataset.fontSize=size
        const body=getComputedStyle($('.chatCanvas .isAgent > .mdBody p'))
        const emphasis=document.querySelectorAll('.chatCanvas .isAgent > .mdBody .mdList strong')
        if(body.fontWeight!=='400'||emphasis.length!==4||[...emphasis].some(el=>getComputedStyle(el.firstElementChild||el).fontWeight!=='700'))throw Error('正文与强调文字的字重异常')
        const px={sm:13,md:14,lg:15}[size]
        if(parseFloat(body.fontSize)!==px || Math.abs(parseFloat(body.lineHeight)-px*1.7)>.01)throw Error('回复字号或行高异常 '+size+' '+body.fontSize+' / '+body.lineHeight)
        const matches=el=>['fontSize','lineHeight','fontFamily','letterSpacing'].every(key=>getComputedStyle(el)[key]===body[key])
        const bad=selectors.filter(s=>!$(s)||![...document.querySelectorAll(s)].every(matches))
        if(bad.length)throw Error(size+' 回复排版不一致 '+bad.join(', '))
      }
      for(const theme of ['light','dark']){
        document.documentElement.dataset.theme=theme
        const toggled=$('.chatCanvas .agentHead:has(.replyToggle) .replyTime')
        const plainHead=$('.chatCanvas .agentHead:not(:has(.replyToggle)) .replyTime')
        const plainReply=$('.chatCanvas .replyHead:not(:has(.replyToggle)) .replyTime')
        const plainName=$('.chatCanvas .agentHead:not(:has(.replyToggle)) .agentName')
        if(!toggled||!plainHead||!plainReply||!plainName)throw Error('缺少无过程或有过程的回复耗时节点')
        if(theme==='dark')await new Promise(r=>setTimeout(r,200))
        const mutedColor=getComputedStyle(toggled).color
        const nameColor=getComputedStyle(plainName).color
        const bodyColor=getComputedStyle($('.chatCanvas .isAgent > .mdBody p')).color
        if(mutedColor===nameColor||mutedColor===bodyColor)throw Error(theme+' 耗时文字未与标题和正文拉开色差 '+mutedColor)
        if(getComputedStyle(plainHead).color!==mutedColor||getComputedStyle(plainReply).color!==mutedColor){
          throw Error(theme+' 无过程回复的耗时颜色未弱化: '+getComputedStyle(plainHead).color+' / '+getComputedStyle(plainReply).color+' (期望 '+mutedColor+')')
        }
      }
      delete document.documentElement.dataset.theme
      return
    }
    if(location.hash==='#searchReply'){
      $('.chatCanvas .replyToggle').click();await wait()
      $('.workSteps summary').click();await wait()
      const reply=$('.chatCanvas .isAgent')
      const rows=reply.querySelectorAll('.workStep')
      const body=reply.querySelector(':scope > .mdBody').getBoundingClientRect()
      if(body.width!==728 || Math.abs(body.left-reply.getBoundingClientRect().left-4)>0.5)throw Error('正文未按 46rem 内容栏对齐')
      if(reply.querySelector('.replyTime').textContent!=='工作了 1 分 58 秒'||!reply.querySelector('.workHeading').textContent.includes('已搜索 3 次'))throw Error('搜索耗时或完成状态丢失')
      if(rows.length!==3||rows[0].querySelector('span').textContent!=='"fxtransit" us nova'||!rows[0].querySelector('.workIcon'))throw Error('网页搜索明细格式不正确')
      const steps=reply.querySelector('.workSteps')
      const label=document.createElement('small')
      label.className='workStepStatus'
      rows[0].append(label)
      for(const status of ['running','failed','waiting']){
        steps.dataset.status=label.dataset.status=status
        for(const el of steps.querySelectorAll('.workHeading,.workIcon,.workStepStatus')){
          const style=getComputedStyle(el)
          if(style.color!==getComputedStyle(steps).color||style.animationName!=='none')throw Error(status+' 执行记录变色或闪烁')
        }
      }
      label.remove()
      steps.dataset.status='done'
      if(reply.querySelectorAll('h3').length!==1||reply.querySelectorAll('.mdList strong').length!==2)throw Error('普通文本被自动加粗或 Markdown 标记丢失')
      await document.fonts.ready
      if(![...document.fonts].some(f=>f.family.includes('Orvix Inter')&&f.status==='loaded'))throw Error('对话字体未加载')
      if(reply.scrollWidth>reply.clientWidth+1)throw Error('执行过程横向溢出')
      return
    }
    if(location.hash==='#sendReply'){
      let cmd
      window.workbenchCommand=async c=>{if(c.Action==='send')cmd=c}
      const field=()=>$('.composerInput'),button=()=>$('.sendBtn')
      const prompt='可以沿用我的浏览器配置吗？'
      field().focus()
      input(field(),prompt);await wait()
      field().dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}));await wait()
      if(document.activeElement!==field())throw Error('回车发送后输入框失焦')
      if(!cmd||field().value||!button().querySelector('rect'))throw Error('发送未清空 '+button().title+' '+document.title)
      if(cmd.ID!==Chats[0].ID||cmd.SendID<=Chats[0].SendID)throw Error('电脑接续手机会话时发送编号过旧')
      const messages=[...Chats[0].Messages,{User:true,Body:prompt}]
      const push=(Status,Messages)=>window.receiveWorkspace({Chats:[{...Chats[0],Status,SendID:cmd.SendID,Messages}],ProcessedSend:0,Selected:1,State:{Projects:[{ID:'p',Name:'Orvix'}]},AgyCatalog:{Models:['gemini-helium'],DefaultModel:'gemini-helium'}})
      push('进行中',messages);await wait()
      push('已完成',[...messages,{Label:'Antigravity',Body:'请在客户端设置里查看。',Context:true}]);await wait()
      if(field().value||button().querySelector('rect')||!button().disabled)throw Error('回复完成后未复位 '+button().title+' '+document.title)
      input(field(),'继续查看');await wait()
      button().focus()
      button().click();await wait()
      if(cmd.Request.Prompt!=='继续查看'||field().value||document.activeElement!==field())throw Error('点击发送后无法直接继续输入')
      document.execCommand('insertText',false,'下一条消息')
      if(field().value!=='下一条消息')throw Error('连续输入失败')
      return
    }
    if(location.hash==='#collapse'){
      const active=reachable('.projGroup .sessionItem.active')
      if(getComputedStyle(active).backgroundColor==='rgba(0, 0, 0, 0)')throw Error('选中会话缺少底色')
      for(const el of [active,active.closest('.sessionList')]){
        if(parseFloat(getComputedStyle(el).borderLeftWidth)>0)throw Error('会话左侧出现竖线')
        for(const pseudo of ['::before','::after']){
          const style=getComputedStyle(el,pseudo)
          if(style.content!=='none' && style.display!=='none' && parseFloat(style.width)<=4 && parseFloat(style.height)>8)throw Error('会话左侧出现装饰竖条')
        }
      }
      const pin=reachable('.projGroup .sessionIdentity .sessionPin')
      if(!pin.parentElement.querySelector('.sessionModel') || !$('.sessionIdentity:has(.sessionPin) .sessionDot'))throw Error('置顶遮盖模型或运行状态')
      const draft='折叠后继续编辑'
      input($('.composerInput'),draft)
      for(const [group,toggle] of [['.projGroup','button.projectFolder'],['.standaloneGroup','.sideSectionHead']]){
        const root=$(group)
        const rows=()=>[...root.querySelectorAll('.sessionTitle')].map(el=>el.textContent).join('|')
        const folder=root.querySelector('button.projectFolder')
        const icon=()=>folder && [...folder.querySelectorAll('path')].find(p=>getComputedStyle(p).display!=='none')?.getAttribute('d')
        const opened=icon()
        folder?.focus()
        if(folder && (folder.getAttribute('aria-expanded')!=='true' || root.querySelectorAll('.projRow svg:not(.projectNewChat svg)').length!==1))throw Error('项目展开图标异常')
        const before=rows()
        if(!before)throw Error('缺少会话列表 '+group)
        root.querySelector(toggle).click();await wait()
        if(folder && (icon()===opened || folder.getAttribute('aria-expanded')!=='false'))throw Error('未切换到闭合文件夹')
        if(root.querySelector('.sessionItem'))throw Error('折叠后仍挂载会话行 '+group)
        root.querySelector(toggle).click();await wait()
        if(folder && (icon()!==opened || document.activeElement!==folder))throw Error('未恢复打开的文件夹')
        if(rows()!==before || $('.composerInput').value!==draft)throw Error('展开后会话或草稿丢失 '+group)
      }
      return
    }
    if(location.hash==='#chat'||location.hash==='#frame')return
    if(location.hash==='#windowClose'){
      const button=reachable('.windowButtons [aria-label="关闭窗口"]')
      button.click();button.click()
      await new Promise(resolve=>setTimeout(resolve,1350))
      if(window.quitRequests!==1)throw Error('窗口消息无响应时未向主进程发送一次退出请求')
      if(button.disabled||!document.body.innerText.includes('主进程未能退出'))throw Error('退出失败未恢复按钮或未显示错误')
      return
    }
    if(location.hash==='#localUpdate'){
      await click('设置')
      const update=reachable('.globalSettingsModal .modalPageActions button')
      update.click();await wait()
      reachable('#confirmCancel').click();await wait()
      if(window.updateRequests)throw Error('取消后仍触发更新')
      update.click();await wait()
      reachable('#confirmAccept').click();await wait()
      if(window.updateRequests!==1||update.disabled||!document.body.innerText.includes('没有新的本地编译版本'))throw Error('更新失败后没有提示或无法重试')
      update.click();await wait()
      reachable('#confirmAccept').click();await wait()
      update.click();await wait()
      if(window.updateRequests!==2||$('#confirmDialog').open)throw Error('重复发送更新请求')
      if(document.body.innerText.includes('没有新的本地编译版本'))throw Error('重试后仍显示旧错误')
      if(!update.disabled||!update.textContent.includes('重启中'))throw Error('等待宿主重启时按钮没有反馈，仍可重复点击')
      return
    }
    if(location.hash.startsWith('#handoff')){
      const rows=[...document.querySelectorAll('.remoteHost .sessionRow')]
      if(rows.length!==2||document.querySelectorAll('.remoteHost').length!==2)throw Error('远程项目列表异常')
      const menu=async el=>{el.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,clientX:148,clientY:382}));await wait()}
      rows[0].click();await wait()
      if(window.lastMove.session!=='7'||window.lastMove.project!=='blog')throw Error('打开了错误的会话')
      await menu(rows[0])
      if(document.body.innerText.includes('移至本机'))throw Error('运行任务不应可迁移')
      await menu(rows[1]);await click('移至本机')
      $('#confirmCancel').click();await wait()
      if(window.lastMove.action!=='open')throw Error('取消仍然迁移')
      await menu(rows[1]);await click('移至本机');$('#confirmAccept').click();await wait()
      if(window.lastMove.action!=='pull'||window.lastMove.version!=='3')throw Error('接收异常')
      await menu($('.sessionItem.active .sessionRow'));await click('移至服务器 · Linux 01')
      if(location.hash==='#handoffConfirm')return
      $('#confirmAccept').click();await wait()
      if(window.pushed.project!=='p'||window.pushed.target!=='linux'||window.lastMove.action!=='open'||window.lastMove.session!=='9')throw Error('发送或打开目标异常')
      return
    }
    if(location.hash.startsWith('#remoteSettings')){
      if($('.sideQuickNav').textContent.includes('手机控制'))throw Error('侧栏仍显示手机控制')
      await click('设置');await click('远程控制')
      await wait()
      const board=reachable('.remoteBoard')
      const activeTab=()=>board.querySelector('.remoteTabs [aria-pressed=true]')?.textContent.trim()
      if([...board.querySelectorAll('.remoteTabs button')].map(b=>b.textContent.trim()).join('/')!=='手机直连/个人服务器/Tailscale 私网'||activeTab()!=='手机直连'||board.textContent.includes('外出使用'))throw Error('远程连接入口异常')
      if(location.hash.startsWith('#remoteSettingsTail')){
        await click('Tailscale 私网')
        if(activeTab()!=='Tailscale 私网'||board.textContent.includes('返回我的设备'))throw Error('私网导航异常')
        await click('开启私网')
        if(location.hash==='#remoteSettingsTailError'){
          if(!board.textContent.includes('DNS 与证书设置'))throw Error('缺少证书入口')
          return
        }
        await click('登录 Tailscale')
        reachable('.remoteQrFrame img')
        if(!board.textContent.includes('我的设备')||board.scrollWidth>board.clientWidth+1)throw Error('私网设备入口异常')
        await click('关闭私网')
        if(board.querySelector('.remoteQrFrame'))throw Error('关闭后仍显示地址')
        await click('开启私网');await click('登录 Tailscale')
        return
      }
      if(location.hash==='#remoteSettingsPhone'||['#remoteSettingsWorker','#remoteSettingsInstall'].includes(location.hash)||location.hash==='#remoteSettingsAccount'||location.hash==='#remoteSettingsLinked'){
        await click('个人服务器')
        if(['#remoteSettingsWorker','#remoteSettingsInstall'].includes(location.hash)){
          await click('自动部署')
          if(activeTab()!=='个人服务器')throw Error('部署时未选中个人服务器')
          await click('收起部署')
          reachable('.remoteAccount input[autocomplete=username]')
          await click('自动部署')
        }
        const form=reachable('.remoteAccount')
        if(board.scrollWidth>board.clientWidth+1)throw Error('远程账号界面异常')
        if(['#remoteSettingsWorker','#remoteSettingsInstall'].includes(location.hash)){
          if(!form.textContent.includes('SSH 主机')||!form.querySelector('input[type=password]'))throw Error('默认浏览器部署表单异常')
          const mode=form.querySelector('select')
          mode.selectedIndex=1;mode.dispatchEvent(new Event('change'));await wait()
          if(!form.textContent.includes('部署执行节点')||form.textContent.includes('HTTPS 证书'))throw Error('执行节点角色异常')
          if(location.hash==='#remoteSettingsWorker')return
          mode.selectedIndex=2;mode.dispatchEvent(new Event('change'));await wait()
          if(form.querySelector('input[type=password]'))throw Error('私网部署表单异常')
          mode.selectedIndex=0;mode.dispatchEvent(new Event('change'));await wait()
          return
        }
        if(location.hash==='#remoteSettingsLinked'||location.hash==='#remoteSettingsPhone'){
          input(form.querySelector('input[type=url]'),'https://orvix.example.com')
          input(form.querySelector('input[autocomplete=username]'),'demo')
          input(form.querySelector('input[type=password]'),'demo-only')
          await wait()
          await click('连接本机')
          if(!board.textContent.includes('在线')||board.querySelector('input[type=password]'))throw Error('账号未连接')
          if(location.hash==='#remoteSettingsPhone'){
            await click('手机直连');await click('生成登录二维码')
            reachable('.remoteQrFrame img')
            await click('取消')
            if(board.querySelector('.remoteQrFrame'))throw Error('二维码未撤回')
            await click('生成登录二维码')
            return
          }
          await click('自动部署')
          if(board.querySelector('#remoteDeployMode').value!=='worker')throw Error('已连接时应默认部署执行服务器')
          await click('收起部署')
          await click('断开本机')
          if(board.querySelector('input[type=password]').value)throw Error('密码仍在表单')
          input(board.querySelector('input[type=password]'),'demo-only')
          await wait();await click('连接本机')
        }
        return
      }
      if(location.hash==='#remoteSettingsStart'){
        if(!board.querySelector('#remoteRoute')||board.querySelector('details')||/指纹|授权项目|高级设置|设备权限/.test(board.textContent))throw Error('连接设置异常')
        return
      }
      if(location.hash==='#remoteSettingsQR'||location.hash==='#remoteSettingsDark'){
        if(board.querySelectorAll('#remoteRoute option').length!==2||board.querySelector('#remoteRoute').value!=='https://192.168.1.24:17836')throw Error('扫码直连应自动选中局域网并排除系统 Tailscale')
        await click('开启并生成二维码')
        await wait()
        const qr=board.querySelector('.remoteQrFrame img')
        if(!qr)throw Error('一键开启未直接生成二维码')
        if(!board.textContent.includes('主屏幕配对码')||!board.textContent.includes('12345678'))throw Error('二维码旁没有主屏幕配对码')
        await qr.decode()
        qr.scrollIntoView({block:'center'})
        if(!qr.naturalWidth||board.scrollWidth>board.clientWidth+1)throw Error('配对二维码异常')
        if(/3A:91:F0:88|指纹|授权项目|高级设置|设备权限/.test(board.textContent))throw Error('配对页出现多余设置')
        return
      }
      if(location.hash==='#remoteSettingsTransfer'){
        await click('确认配对')
        await click('主屏幕配对')
        if(!board.textContent.includes('12345678')||board.scrollWidth>board.clientWidth+1)throw Error('切换配对码显示异常')
        await click('取消配对')
        if(!board.textContent.includes('手机已配对'))throw Error('取消后丢失原授权')
        await click('主屏幕配对')
        return
      }
      if(!board.textContent.includes('192837')||board.scrollWidth>board.clientWidth+1)throw Error('远程授权信息异常或横向溢出')
      return
    }
    // 浏览器对 color-mix 返回归一化的 color(srgb ...)，普通 rgb 则为 0–255。
    function luminance(rgb){
      const channels=rgb.match(/[\\d.]+/g).map(Number)
      if(channels.length!==3)throw Error('对比度需要不透明颜色 '+rgb)
      const scale=rgb.startsWith('color(srgb ')?1:255
      return channels.reduce((sum,value,i)=>{
        const c=value/scale
        return sum+[.2126,.7152,.0722][i]*(c<=.04045?c/12.92:((c+.055)/1.055)**2.4)
      },0)
    }
    if(location.hash==='#sidebarColors'){
      const root=document.documentElement,side=$('.sidebar')
      const row=$('.sessionItem').cloneNode(true),tag=row.querySelector('.sessionSubTag')
      row.style.transition='none'
      $('.sessionList').append(row)
      for(const palette of ['default','terracotta','graphite']){
        if(palette==='default')delete root.dataset.palette
        else root.dataset.palette=palette
        for(const mode of ['light','dark']){
          root.style.colorScheme=mode
          for(const active of [false,true]){
            row.classList.toggle('active',active)
            const bg=luminance(getComputedStyle(active?row:side).backgroundColor)+.05
            for(const status of ['标题','','进行中','待确认','失败','已停止','草稿','等待中','超时']){
              if(status)tag.dataset.status=status
              else delete tag.dataset.status
              const fg=luminance(getComputedStyle(status==='标题'?row.querySelector('.sessionTitle'):tag).color)+.05
              if(Math.max(bg/fg,fg/bg)<4.5)throw Error([palette,mode,active?'选中':'普通',status||'时间','对比度不足'].join(' '))
            }
          }
        }
      }
      row.remove()
      return
    }
    if(location.hash==='#motion'||location.hash==='#reducedMotion'){
      const side=$('.sidebar'), width=side.offsetWidth
      const frame=()=>new Promise(resolve=>requestAnimationFrame(resolve))
      $('[aria-label="收起侧边栏"]').click();await frame()
      if(side.offsetWidth||!side.inert)throw Error('侧栏未在首帧收起')
      $('[aria-label="展开侧边栏"]').click();await frame()
      if(side.getBoundingClientRect().right!==width||side.inert)throw Error('侧栏展开后没有立即恢复')
      $('button[title^="设置"]').click();await frame()
      const card=$('.globalSettingsModal'), veil=getComputedStyle(card.parentElement)
      if(veil.opacity!=='1'||veil.backdropFilter!=='none'||getComputedStyle(card).transform!=='none')throw Error('设置首帧仍有遮罩过渡、模糊或缩放')
      const tab=document.querySelectorAll('.settingsTabBtn')[1]
      tab.focus();tab.click();await wait()
      if(document.activeElement!==tab||getComputedStyle($('.settingsBody')).animationName!=='none')throw Error('切换分类仍有动画或丢失焦点')
      if(location.hash==='#reducedMotion'&&[side,card].some(el=>getComputedStyle(el).animationName!=='none'))throw Error('未遵循减少动态效果偏好')
      return
    }
    if(location.hash.startsWith('#settings')){
      await click('设置')
      const preview=$('.fontPreviewCard'),code=$('.fontPreviewCode')
      if(code.scrollWidth>code.clientWidth+1||preview.scrollWidth>preview.clientWidth+1)throw Error('字体预览横向溢出')
      const root=document.documentElement
      const scheme=root.style.colorScheme,initialPalette=root.dataset.palette
      const tabs=$('.settingsBody .segTabs')
      for(const palette of ['default','terracotta','graphite']){
        if(palette==='default')delete root.dataset.palette
        else root.dataset.palette=palette
        for(const mode of ['light','dark']){
          root.style.colorScheme=mode
          const bg=luminance(getComputedStyle(preview).backgroundColor)+.05
          for(const token of code.children){
            const fg=luminance(getComputedStyle(token).color)+.05
            if(Math.max(fg/bg,bg/fg)<4.5)throw Error([palette,mode,token.className,'预览对比度不足'].join(' '))
          }
          const track=luminance(getComputedStyle(tabs).backgroundColor)+.05
          const thumb=luminance(getComputedStyle(tabs,'::before').backgroundColor)+.05
          if(thumb/track<1.1)throw Error([palette,mode,'选中底色难辨'].join(' '))
        }
      }
      root.style.colorScheme=scheme
      if(initialPalette)root.dataset.palette=initialPalette
      else delete root.dataset.palette
      await find()
      const filter=reachable('.settingsFilter')
      filter.click();await wait()
      if(filter.getAttribute('aria-pressed')!=='true')throw Error('未筛选非默认')
      filter.click();await wait()
      await find()
      const search=reachable('.settingsSearch input')
      if(document.activeElement!==search)throw Error('未聚焦设置查找')
      input(search,'主题');await wait()
      for(const palette of ['terracotta','graphite','default']){
        const swatch=reachable('[data-swatch="'+palette+'"]')
        swatch.closest('button').click();await wait()
        if((root.dataset.palette||'default')!==palette)throw Error('配色未预览 '+palette)
        for(const [index,theme] of ['light','dark','system'].entries()){
          const row=swatch.closest('.settingRow').nextElementSibling
          row.querySelectorAll('button')[(index+1)%3].click();await wait()
          if((root.dataset.theme||'system')!==theme||(root.dataset.palette||'default')!==palette)throw Error('明暗和配色互相覆盖')
        }
      }
      input(search,'暖陶');await wait()
      reachable('[data-swatch="terracotta"]').click();await wait()
      await click('撤销本页修改')
      if(root.dataset.palette||$('.settingsPending'))throw Error('撤销未恢复默认配色')
      input(search,'活跃会话上限');await wait()
      const sessions=()=>$('.settingsBody [aria-label="活跃会话上限"]')
      const limit=sessions().value
      input(sessions(),'301');await wait()
      input(search,'终端字号');await wait()
      await click('保存设置')
      await wait()
      if(document.activeElement!==sessions()||sessions().getAttribute('aria-invalid')!=='true')throw Error('未定位跨页设置错误')
      reachable('.settingsBody [aria-label="活跃会话上限"]')
      input(sessions(),limit);await wait()
      if($('.settingsIssue')||sessions().hasAttribute('aria-invalid'))throw Error('修正后仍有错误提示')
      input(search,'不存在的选项');await wait()
      await click('清除筛选')
      input(search,'启动时显示');await wait()
      $('.settingsBody .segTabs button:last-child').click();await wait()
      if(!$('.settingsPending'))throw Error('未显示未保存设置')
      await click('撤销本页修改')
      if($('.settingsPending'))throw Error('撤销设置失败')
      input(search,'体验复核');await wait()
      if($('input[aria-labelledby="setting-agent-uiReview"]'))throw Error('仍显示收尾复核')
      input(search,'下一句建议');await wait()
      const suggestions=()=>$('input[aria-labelledby="setting-agent-promptSuggestions"]')
      const initial=suggestions().checked
      suggestions().click();await wait()
      if(!$('.settingsPending'))throw Error('切换未标记修改')
      await click('撤销本页修改')
      if(suggestions().checked!==initial)throw Error('撤销后未恢复')
      suggestions().click();await wait()
      input(search,'石墨');await wait()
      reachable('[data-swatch="graphite"]').click();await wait()
      await click('保存设置')
      await wait()
      await click('设置')
      if(window.previewSettings.appearance.palette!=='graphite'||root.dataset.palette!=='graphite')throw Error('重新打开后配色丢失')
      input($('.settingsSearch input'),'下一句建议');await wait()
      if(suggestions().checked===initial)throw Error('重新打开后未保持设置')
      input($('.settingsSearch input'),'');await wait()
      await click('Agent')
      suggestions().scrollIntoView({block:'center'})
      await wait()
      reachable('[aria-label="关闭设置"]')
      const nav=$('.globalSettingsLayout .settingsNav')
      if(nav.scrollWidth>nav.clientWidth+1)throw Error('设置分类被截断')
      if($('.globalSettingsLayout').scrollWidth>$('.globalSettingsLayout').clientWidth+1)throw Error('设置横向溢出')
      return
    }
    if(location.hash.startsWith('#hubCatalog')){
      const packet={State:{Projects:[{ID:'p',Name:'Orvix'}]},Chats,InstanceReady:true,Profiles:['One','Off'],
        Configs:[{Name:'One',Label:'示例账号',Home:'D:/demo'},{Name:'Off',Disabled:true}],
        Health:{One:{Login:'已配置',AuthMode:'custom',ServiceHost:'relay.example',EnvBinding:'binding',EnvKeySaved:true,BaseURL:'https://relay.example/v1'}},
        Stars:['Codex@One|example-8'],Catalogs:{One:{Models:Array.from({length:12},(_,i)=>({Model:'example-'+i,ContextWindow:128000}))}}}
      window.receiveWorkspace(packet);await wait()
      const events=[]
      window.workbenchCommand=async cmd=>events.push(cmd)
      await click('Agent 管理')
      $('.railAccountItem:not(.disabled)').click();await wait()
      const grid=$('.modelCatalogGrid')
      if(!grid||grid.children.length!==12||!grid.firstElementChild.classList.contains('starred'))throw Error('模型目录或收藏顺序异常')
      const cols=getComputedStyle(grid).gridTemplateColumns.split(' ').length
      if(cols!==(location.hash.endsWith('Small')?1:2))throw Error('模型列数异常 '+cols)
      if($('#importedApiKey'))throw Error('已保存密钥仍显示输入框')
      if(!$('.railAccountItem.disabled')||$('.railEnabledOnly,.modelBatchToggle,.modelCatalogSearch,.modelBatchBar'))throw Error('禁用账号不可见或仍显示多余控件')
      if($('.modelCatalogTools').children.length!==2)throw Error('模型工具栏应仅保留收藏筛选和刷新')
      await click('更换密钥')
      if(document.activeElement!==$('#importedApiKey'))throw Error('更换密钥未聚焦')
      $('.importedKeyRow .textBtn').click();await wait()
      if($('#importedApiKey')||document.activeElement!==$('.replaceImportedKey')||events.some(e=>e.Action==='saveCodexProvider'))throw Error('取消更换密钥异常')
      const copy=grid.querySelector('.modelCopy')
      copy.focus();await wait();await Promise.all(copy.getAnimations().map(a=>a.finished))
      if(getComputedStyle(copy).opacity!=='1')throw Error('键盘聚焦未显示复制按钮')
      $('.modelFavFilterBtn').click();await wait()
      if(grid.children.length!==1||!grid.firstElementChild.classList.contains('starred'))throw Error('收藏筛选异常')
      $('.modelFavFilterBtn').click();await wait()
      if(grid.children.length!==12)throw Error('未恢复全部模型')
      grid.querySelector('.modelCatalogRow:not(.starred) .modelStarBtn').click();await wait()
      const stars=events.filter(e=>e.Action==='favorite')
      if(stars.length!==1||stars[0].Request.Profile!=='One'||stars[0].Request.Model!=='example-0')throw Error('单个模型收藏异常')
      $('.hubDetailBody').scrollTop=0
      for(const sel of ['.hubLayout','.hubDetailBody','.modelCatalogGrid'])if($(sel).scrollWidth>$(sel).clientWidth+1)throw Error(sel+' 横向溢出')
      return
    }
    if(location.hash.startsWith('#hub')){
      await click('Agent 管理')
      const add=reachable('.railAddSelect')
      add.value='Codex';add.dispatchEvent(new Event('change',{bubbles:true}));await wait()
      reachable('[aria-label="关闭 Agent 管理"]')
      if(!$('.hubDetailBody').textContent.includes('登录官方账号')||sends.length)throw Error('未打开账号添加方式')
      await click('导入 .codex 目录')
      input($('[aria-label="已有配置目录路径"]'),'C:/Users/demo/.codex')
      input($('[aria-label="账户文件夹"]'),'C:/Users/demo/.codex4')
      await wait()
      await wait()
      reachable('.inlineActionFoot .primary')
      if(location.hash==='#hubSmall') {
        if($('.hubDetailBody').scrollWidth>$('.hubDetailBody').clientWidth+1)throw Error('双目录表单横向溢出')
      }
      let imported,change
      window.workbenchCommand=async cmd=>{
        if(cmd.Action==='addProfile'||cmd.Action==='saveProfile'){imported=cmd.Config;change=cmd.SendID}
      }
      await click('导入目录')
      if(imported?.Home!=='C:/Users/demo/.codex4'||imported.ConfigHome!=='C:/Users/demo/.codex')throw Error('双目录提交错误')
      const accept=async()=>{
        window.receiveWorkspace({State:{Projects:[{ID:'p',Name:'Orvix'}]},Chats,InstanceReady:true,Configs:[imported],Changed:change,Running:{[imported.Name]:1},Health:{[imported.Name]:{Managed:false}}})
        await wait()
      }
      await accept()
      if($('.hubDetailBody').textContent.includes('运行中 1/3'))throw Error('仍显示运行数')
      const edit=async()=>{reachable('.accountFolders button').click();await wait()}
      await edit()
      input($('.folderEditor input'),'C:/Users/demo/.other')
      $('.folderActions button').click();await wait()
      await edit()
      if($('.folderEditor input').value!==imported.ConfigHome)throw Error('取消未恢复')
      input($('.folderEditor input'),'C:/Users/demo/.config')
      await wait()
      reachable('.folderActions button[type=submit]').click();await wait()
      if(imported.ConfigHome!=='C:/Users/demo/.config')throw Error('未提交目录修改')
      await accept()
      if(!$('.accountFolders').textContent.includes('.config'))throw Error('未更新目录摘要')
      if(location.hash==='#hubSmall')await edit()
      for(const sel of ['.hubLayout','.hubDetailBody'])if($(sel).scrollWidth>$(sel).clientWidth+1)throw Error(sel+' 横向溢出')
      return
    }
    if(location.hash.startsWith('#automation')){
      if($('.sideQuickNav').textContent.includes('自动化任务'))throw Error('侧栏仍显示自动化任务')
      await click('需求管理');await click('自动化任务')
      if(!$('.autoRow:last-child .planSecondary').disabled)throw Error('已移除项目仍允许执行')
      await click('智能巡检')
      if($('.planEditor .planPrimary').textContent.trim()!=='开始巡检'||$('.planEditor input[type=time]')||!$('.planEditor').textContent.includes('隔离修复'))throw Error('默认巡检设置错误')
      async function chooseTask(label,value){
        const field=$('.planEditor [aria-label="'+label+'"]')
        field.value=value;field.dispatchEvent(new Event('change',{bubbles:true}));await wait()
        if(field.value!==value)throw Error(label+'未生效')
      }
      async function chooseFast(){
        await chooseTask('任务模型','m-fast')
        await chooseTask('任务推理强度','high')
        await chooseTask('任务速度','priority')
      }
      await chooseFast()
      if($('.planBody').scrollWidth>$('.planBody').clientWidth+1)throw Error('巡检表单溢出')
      if(['#automationSmall','#automationInspect'].includes(location.hash)){
        const start=$('.planEditor .planPrimary')
        start.scrollIntoView({block:'nearest'});await wait()
        reachable('.planEditor .planPrimary')
        return
      }
      await chooseTask('任务模型','gpt-5')
      if($('.planEditor [aria-label="任务速度"]'))throw Error('切换模型后仍显示 Fast')
      const repeat=$('.planEditor .autoFields:last-of-type select')
      repeat.value='daily';repeat.dispatchEvent(new Event('change'));await wait()
      if(!$('.planEditor input[type=time]')||$('.planEditor .planPrimary').textContent.trim()!=='创建任务')throw Error('定时巡检设置错误')
      await click('取消')
      await click('编辑')
      input($('.automationBoard textarea'),'检'.repeat(5400));await wait()
      if(!$('.autoLimit') || !$('.planEditor .planPrimary').disabled)throw Error('未提示超长输入')
      input($('.automationBoard textarea'),'检查服务启动和日志');await wait()
      await click('返回对话');await click('需求管理');await click('自动化任务')
      if($('.automationBoard textarea').value!=='检查服务启动和日志')throw Error('切换后丢失草稿')
      if($('.planBody').scrollWidth>$('.planBody').clientWidth+1)throw Error('表单溢出')
      await click('保存修改')
      await find()
      input($('.planTools input'),'Orvix 启动');await wait()
      if(document.querySelectorAll('.autoRow').length!==1 || sends.length)throw Error('自动化检索或提交异常')
      input($('.planTools input'),'');await wait()
      await click('智能巡检');await chooseFast();await click('开始巡检')
      if(!$('.autoRow').textContent.includes('手动巡检')||$('.autoRow').textContent.includes('暂停')||$('.autoRow').textContent.includes('下次'))throw Error('手动巡检状态错误')
      return
    }
    async function find(){document.dispatchEvent(new KeyboardEvent('keydown',{key:'f',ctrlKey:true,bubbles:true,cancelable:true}));await wait()}
    if(location.hash==='#chatDocs'){
      const original=window.fetch,opened=[]
      let copied,revealed,missing=true
      Object.defineProperty(navigator,'clipboard',{value:{writeText:async text=>{copied=text}}})
      window.fetch=async(url,opt)=>{
        if(url.startsWith('/api/chat-preview?')){
          if(missing)return new Response('找不到文件',{status:404})
          const q=new URLSearchParams(url.split('?')[1])
          if(q.get('session')==='1'&&q.get('resolve')==='1')return Response.json({Path:'D:/chat/1/'+q.get('path')})
        }
        if(url==='/api/chat/open-local'){opened.push(JSON.parse(opt.body).path);return Response.json({})}
        if(url==='/api/chat/reveal-local'){revealed=JSON.parse(opt.body).path;return Response.json({})}
        return original(url,opt)
      }
      await click('下载最新版 PPT')
      if(opened.length||!document.body.innerText.includes('找不到文件'))throw Error('缺失文档提示异常')
      missing=false
      await click('下载最新版 PPT')
      await click('查看最新版 PDF')
      if(opened.join('|')!=='D:/chat/1/输出/技术 汇报.pptx|D:/chat/1/输出/技术 汇报.pdf')throw Error('独立会话文档打开失败 '+opened.join('|'))
      for(const [ext,label] of [['pptx','复制路径'],['pdf','在文件资源管理器中打开']]){
        const link=reachable('[data-project-file$=".'+ext+'"]')
        link.focus()
        if(document.activeElement!==link)throw Error('文件链接无法聚焦')
        link.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,clientX:350,clientY:300}))
        await wait()
        await click(label)
      }
      if(copied!==opened[0]||revealed!==opened[1])throw Error('文档菜单路径不一致')
      return
    }
    if(location.hash.startsWith('#htmlDemo')){
      const origin=[...document.querySelectorAll('button')].find(el=>el.textContent.trim()==='打开完整交互演示')
      await click('打开完整交互演示')
      const frame=reachable('.demoPane iframe')
      const url=new URL(frame.src)
      if(url.searchParams.get('session')!=='1'||url.searchParams.get('path')!=='D:/repo/build/demo.html'||frame.getAttribute('sandbox')!=='allow-scripts')throw Error('演示路径或隔离异常')
      const title=reachable('.demoPane .browserTabBar button.demoTitle')
      const close=reachable('.demoPane [aria-label="关闭交互预览"]')
      const overlay=innerWidth<=820
      if($('.workspace').inert!==overlay||$('.sidebar').inert!==overlay)throw Error('预览背景可交互状态错误')
      if(overlay&&document.activeElement!==title)throw Error('窄屏打开预览后焦点未进入预览')
      if(title.textContent.trim()!=='demo.html'||close.getBoundingClientRect().left-title.getBoundingClientRect().right>10)throw Error('关闭按钮应紧邻演示标题')
      title.click();await wait()
      if(frame.isConnected)throw Error('重新加载没有重建预览')
      await click('关闭交互预览')
      if($('.demoPane'))throw Error('演示未关闭')
      if($('.workspace').inert||$('.sidebar').inert||document.activeElement!==origin)throw Error('预览关闭后未恢复入口焦点')
      await click('打开完整交互演示')
      const preview=reachable('.demoPane iframe')
      preview.srcdoc='<meta charset="utf-8"><style>body{font:15px system-ui;padding:24px;color:#242635}button{border:none;border-radius:8px;background:#2463eb;color:white;padding:10px 18px}</style><h2>交互原型</h2><button>试一试</button><script>document.querySelector("button").onclick=e=>e.target.textContent="已完成";document.querySelector("button").click();parent.postMessage("demo-ok","*")<'+'/script>'
      await new Promise((resolve,reject)=>{
        const timer=setTimeout(()=>reject(Error('演示脚本未运行')),2000)
        window.addEventListener('message',e=>{if(e.source===preview.contentWindow&&e.origin==='null'&&e.data==='demo-ok'){clearTimeout(timer);resolve()}})
      })
      return
    }
    if(location.hash==='#fileLine'){
      $('.chatCanvas [data-file-line="42"]').click();await wait();await wait()
      reachable('.filePreviewModal .targetLine[data-line="42"]')
      return
    }
    if(location.hash.startsWith('#historyFind')){
      await find()
      input($('.chatSearchBar input'),'早期记录');await wait();await wait()
      if($('.chatSearchCount')?.textContent.trim()!=='1 / 1')throw Error('长对话搜索遗漏首屏以外的消息')
      reachable('.chatCanvas .highlightJump')
      reachable('[aria-label="关闭查找"]')
      const jump=$('.chatSearchBar').querySelectorAll('button.textBtn')
      if(Math.abs(jump[0].offsetTop-jump[1].offsetTop)>2)throw Error('查找跳转按钮换行分离')
      return
    }
    if(location.hash.startsWith('#projectEnv')){
      window.receiveWorkspace({Chats,State:{Projects:[{ID:'p',Name:'Orvix'}]},Selected:1})
      window.receiveDesktop({Tasks:{p:[{ID:'ui',Name:'开发',Service:true,Info:{pid:0}}]}})
      await wait()
      $('.sideQuickNav .navItem:last-child').click();await wait()
      await click('项目设置 · Orvix')
      await click('保存设置')
      const command=reachable('[data-project-field="command"]')
      if(document.activeElement!==command||!$('.taskEditCard:nth-last-child(1) .taskEditForm'))throw Error('未聚焦出错的第二条命令')
      input(command,'build');await wait()
      await click('运行环境与变量')
      const reach=async selector=>{
        $(selector).scrollIntoView({block:'center'})
        await wait()
        return reachable(selector)
      }
      const importButton=await reach('.settingsBody button[aria-expanded]')
      importButton.click();await wait()
      const select=await reach('.envImportBox select')
      if($('.envImportBox').textContent.includes('example'))throw Error('预览未遮罩')
      select.value='.env.local';select.dispatchEvent(new Event('change',{bubbles:true}));await wait()
      if($('.envImportList').scrollWidth>$('.envImportList').clientWidth+1)throw Error('长变量名横向溢出')
      select.value='.env';select.dispatchEvent(new Event('change',{bubbles:true}));await wait()
      const button=name=>[...document.querySelectorAll('.envImportBox button')].find(b=>b.textContent===name)
      await reach('.envImportActions .textBtn')
      await click('全不选')
      if(!button('导入选中变量').disabled)throw Error('空选仍可导入')
      await click('仅选新增')
      if($('.envImportItem input').checked)throw Error('仅选新增仍会覆盖变量')
      ;(await reach('.envImportActions .primaryBtn')).click();await wait()
      if($('.envImportBox')||$('.envRow input[aria-label="变量值 2"]').type!=='password')throw Error('导入后未遮罩')
      if($('.settingsBody').scrollWidth>$('.settingsBody').clientWidth+1)throw Error('变量编辑横向溢出')
      await click('关闭项目设置')
      reachable('#confirmCancel').click();await wait()
      if(!$('.settingsModal')||$('.envRow input[aria-label="变量值 1"]').value!=='1')throw Error('放弃修改取消后丢失原值')
      $('.settingsModal').dispatchEvent(new KeyboardEvent('keydown',{key:'s',ctrlKey:true,bubbles:true,cancelable:true}))
      await wait();await wait()
      if($('.settingsModal')||!window.savedDemo?.env.startsWith('PORT=1')||!window.savedDemo.env.includes('API_TOKEN=')||window.savedDemo.tasks[1].command!=='build')throw Error('快捷键保存失败')
      return
    }
    if(location.hash.startsWith('#services')){
      const Projects=[{ID:'p',Name:'Orvix',Group:'工作台'},{ID:'q',Name:'订单中心',Group:'业务服务'}]
      window.receiveWorkspace({Chats,State:{Projects},Selected:1})
      const live={pid:2,cpu:1.3,memory:96,seconds:154,healthStatus:'healthy'}
      const Tasks={p:[
        {ID:'ui',Name:'前端开发',Service:true,Command:'npm run dev',Info:{...live,ports:[5173]}},
        {ID:'test',Name:'单元测试',Command:'npm test',Info:{status:'stopped'}}],
        q:[{ID:'api',Name:'订单接口',Service:true,Command:'go run .',Info:{...live,ports:[8080],healthStatus:'unhealthy',healthDetail:'HTTP 503 异常'}},
        {ID:'job',Name:'事件队列',Service:true,Info:{pid:0,status:'failed',phase:'restarting',restartAt:Date.now()+7000}}]}
      window.receiveDesktop({Tasks})
      await wait()
      $('.sideQuickNav .navItem:last-child').click();await wait()
      reachable('[aria-label="查找服务"]')
      await find()
      if(document.activeElement!==$('.serviceFind input'))throw Error('快捷键未聚焦服务搜索')
      input(document.activeElement,'Orvix npm 5173');await wait()
      if(!$('.spcCmdLine') || document.querySelectorAll('.spcRow').length!==1)throw Error('服务检索错误')
      const stop=reachable('.stopServices')
      stop.focus()
      stop.click();await wait()
      const message=$('#confirmMessage').textContent
      if(!message.includes('3 个任务')||!message.includes('2 项被当前筛选隐藏')||!message.includes('事件队列（等待重启）'))throw Error('批量停止范围不明确')
      if(document.activeElement!==$('#confirmCancel'))throw Error('危险操作未默认聚焦取消')
      reachable('#confirmCancel').click();await wait()
      if($('#confirmDialog').open||document.activeElement!==stop||$('.serviceFind input').value!=='Orvix npm 5173')throw Error('取消后未恢复焦点或筛选')
      reachable('[aria-label="清空服务关键词"]').click();await wait()
      if(document.activeElement!==$('.serviceFind input')||document.activeElement.value)throw Error('清空服务关键词未保留焦点')
      document.activeElement.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}));await wait()
      if($('.serviceFind')||!$('.servicesPage'))throw Error('退出查找关闭了服务总览')
      if(document.activeElement!==$('[aria-label="查找服务"]'))throw Error('退出查找未回焦')
      await click('表格')
      if(!$('.svcTable')?.textContent.includes('取消重启'))throw Error('表格缺少取消重启')
      if(!$('.liveTask [data-health="unhealthy"]'))throw Error('侧栏未反映健康检查异常')
      if(location.hash!=='#servicesTable')await click('卡片')
      if(location.hash==='#services'){
        const toggle=reachable('.spcCollapseBtn')
        toggle.focus();toggle.querySelector('strong').click();await wait()
        if(toggle.getAttribute('aria-expanded')!=='false')throw Error('项目名无法收起卡片')
        toggle.querySelector('svg').dispatchEvent(new MouseEvent('click',{bubbles:true}));await wait()
        if(toggle.getAttribute('aria-expanded')!=='true'||document.activeElement!==toggle)throw Error('卡片未恢复')
      }
      if(location.hash==='#servicesFind'){await find();input(document.activeElement,'订单');await wait()}
      for(const sel of ['.servicesPage','.serviceToolbar','.servicesBody']){
        if($(sel).scrollWidth>$(sel).clientWidth+1)throw Error(sel+' 横向溢出')
      }
      return
    }
    if(location.hash==='#uploadSwitch'){
      const original=window.fetch
      let resolveUpload
      const upload=()=>{
        const files=new DataTransfer()
        files.items.add(new File(['sample'],'record.txt'))
        $('.composerInput').dispatchEvent(new ClipboardEvent('paste',{clipboardData:files,bubbles:true,cancelable:true}))
      }
      const select=async i=>{
        Array.from(document.querySelectorAll('.sessionRow')).find(r=>r.innerText.includes(Chats[i].Title)).click()
        await wait()
      }
      window.fetch=(url,opt)=>String(url).startsWith('/api/chat/attachment?')?Promise.reject(Error('Failed to fetch')):original(url,opt)
      upload();await wait()
      if(!document.body.innerText.includes('附件上传失败'))throw Error('离线失败未提示')
      window.fetch=(url,opt)=>String(url).startsWith('/api/chat/attachment?')?new Promise(r=>resolveUpload=()=>r(original(url,opt))):original(url,opt)
      upload();await wait()
      await select(1)
      resolveUpload();window.fetch=original;await wait()
      if($('.attachStrip')?.textContent.includes('record.txt'))throw Error('附件串入其他草稿')
      await select(0)
      if(!$('.attachStrip')?.textContent.includes('record.txt')||document.body.innerText.includes('附件上传失败'))throw Error('切回后附件或提示异常')
      const files=new DataTransfer()
      const canvas=document.createElement('canvas')
      const png=await new Promise(resolve=>canvas.toBlob(resolve))
      files.items.add(new File([png],'photo.png',{type:'image/png'}))
      files.items.add(new File(['sample'],'clip.mp4',{type:'video/mp4'}))
      const input=$('.composerInput')
      input.focus()
      input.dispatchEvent(new ClipboardEvent('paste',{clipboardData:files,bubbles:true,cancelable:true}))
      await wait()
      if(document.activeElement!==input||!$('.attachThumb')||!$('.attachStrip').textContent.includes('clip.mp4'))throw Error('混合粘贴未保留图片、视频或焦点')
      reachable('.sendBtn').click()
      await wait()
      const request=JSON.parse(sends.at(-1)).Request
      if(!request.ImageURL?.startsWith('data:image/png')||!request.UploadedFiles.some(f=>f.Name==='clip.mp4'&&f.ID))throw Error('未发送图片或视频')
      return
    }
    const box=$('.composerInput')
    if(location.hash==='#focus'){
      const resume=async()=>{
        window.receiveWindowActive(false)
        await wait()
        window.receiveWindowActive(true)
        await wait()
      }
      input(box,'继续编辑草稿')
      box.focus()
      box.setSelectionRange(2,2)
      box.blur()
      await resume()
      if(document.activeElement!==box||box.selectionStart!==2)throw Error('切回窗口未恢复输入位置')
      const search=document.createElement('input')
      // 测试输入框不参与页面排版，避免聚焦时把整个工作台向上滚动。
      const pageTop=document.querySelector('#app').getBoundingClientRect().top
      search.style.cssText='position:fixed;top:45%;left:50%'
      document.body.append(search)
      search.focus()
      await resume()
      if(document.activeElement!==search)throw Error('切回窗口抢走其他输入框焦点')
      if(document.querySelector('#app').getBoundingClientRect().top!==pageTop)throw Error('测试输入框导致工作台滚动')
      search.remove()
      const modal=$('#confirmDialog')
      modal.showModal()
      await resume()
      if(!modal.contains(document.activeElement))throw Error('切回窗口弹窗失焦')
      modal.close()
      await resume()
      return
    }
    // 校验实际命中元素，避免脚本 click 穿透窗口按钮或停靠面板。
    function reachable(selector){
      const el=$(selector),r=el?.getBoundingClientRect()
      if(!r?.width||!r.height)throw Error(selector+' 不可见')
      const hit=document.elementFromPoint(r.left+r.width/2,r.top+r.height/2)
      if(!el.contains(hit))throw Error(selector+' 被遮挡 '+(hit?.closest('button')?.getAttribute('aria-label')||hit?.className))
      return el
    }
    if(location.hash==='#favoriteEffort'){
      window.receiveWorkspace({Chats,InstanceReady:true,Configs:[{Name:'Codex'}],AgyCurrent:'g1',
        AgyAccounts:[{ID:'g1',SignedIn:true}],AgyCatalog:{Models:['gemini-helium'],Efforts:{'gemini-helium':['low','high']}},
        Stars:['Antigravity|gemini-helium'],State:{Projects:[{ID:'p',Name:'Orvix'}]},Selected:1})
      await wait()
      const trigger=reachable('.modelTrigger')
      trigger.click();await wait()
      reachable('.favMode .pickerRow').dispatchEvent(new PointerEvent('pointerenter'))
      await new Promise(r=>setTimeout(r,160))
      for(const level of ['High','Low']){
        const button=[...document.querySelectorAll('.pickerLevel')].find(b=>b.firstElementChild.textContent===level)
        if(!button)throw Error('缺少档位 '+level)
        button.click();await wait()
        if(!$('.pickerFavTile.active')||$('.pickerSearch'))throw Error('跨 Agent 选档跳出收藏')
        if(!trigger.textContent.includes('Helium')||trigger.querySelector('.effortBadge')?.textContent!==level)throw Error('收藏档位未生效')
      }
      return
    }
    if(location.hash==='#keyRejected'){
      const Models=[{Model:'shared'}]
      const packet={Chats,InstanceReady:true,Configs:[{Name:'Codex',Label:'测试账号'}],
        Health:{Codex:{Managed:true,AuthMode:'apikey',Login:'已登录（API 密钥）'}},
        State:{Projects:[{ID:'p',Name:'Orvix'}]},Selected:1}
      window.receiveWorkspace({...packet,Catalogs:{Codex:{Models,KeyError:true,Error:'密钥无效或已过期（HTTP 401）'}}});await wait()
      const note=reachable('.composerNote.err')
      if(!note.textContent.includes('测试账号')||!note.textContent.includes('401')||!note.textContent.includes('修改配置'))throw Error('未提示密钥失效')
      const trigger=reachable('.modelTrigger')
      trigger.click();await wait()
      if(reachable('.pickerStatus.err').textContent!=='密钥异常')throw Error('模型选择器缺少密钥异常提示')
      trigger.click();await wait()
      reachable('.composerNote.err .textBtn').click();await wait()
      if(!commands.some(c=>c.Action==='probeProfile'&&c.Request.Profile==='Codex'))throw Error('未重试当前账号')
      window.receiveWorkspace({...packet,Catalogs:{Codex:{Models,Error:''}}});await wait()
      if(document.querySelector('.composerNote.err'))throw Error('恢复后残留密钥错误')
      return
    }
    if(location.hash==='#profileFavorites'){
      const Models=[{Model:'shared'}]
      const packet={Chats,InstanceReady:true,Configs:[{Name:'Codex'},{Name:'Codex4'}],
        Catalogs:{Codex:{Models},Codex4:{Models:[...Models,{Model:'deepseek'}]}},
        Stars:['Codex@Codex4|deepseek'],State:{Projects:[{ID:'p',Name:'Orvix'}]},Selected:1}
      window.receiveWorkspace(packet);await wait()
      reachable('.modelTrigger').click();await wait()
      if(!$('.favMode .modelOption')?.innerText.includes('Codex4')||$('.pickerEmptyState'))throw Error('其他账号收藏未显示')
      $('.favMode .starBtn').focus();await wait()
      reachable('.favMode .starBtn').click();await wait()
      if(commands.find(c=>c.Action==='favorite')?.Request?.Profile!=='Codex4')throw Error('取消收藏账号错误')
      window.receiveWorkspace({...packet,Stars:['Codex@Codex|shared','Codex@Codex4|shared']});await wait()
      if(document.querySelectorAll('.favMode .modelOption').length!==2)throw Error('同名收藏被合并')
      reachable('.favMode:last-child .modelOption').click();await wait()
      if(!$('.modelTrigger').getAttribute('aria-label').includes('Codex4'))throw Error('收藏未切换到所属账号')
      if(!$('.pickerFavTile.active'))throw Error('跨账号选模型跳出收藏')
      return
    }
    if(location.hash.startsWith('#modelTabs')){
      const Models=['gpt-5','gpt-5-mini'].map((Model,i)=>({Model,ServiceTiers:[{ID:'priority'}],
        SupportedReasoningEfforts:(i?['low','medium','high']:['low','medium','high','xhigh','max','ultra','persistent']).map(ReasoningEffort=>({ReasoningEffort}))}))
      window.receiveWorkspace({Chats,Models,InstanceReady:true,Configs:[{Name:'Codex',Home:'D:/c1'},{Name:'Claude',Claude:true,Home:'D:/cl'}],
        Health:{Codex:{Login:'已登录'},Claude:{Login:'已登录'}},Stars:['Codex|gpt-5','Codex|gpt-5-mini'],State:{Projects:[{ID:'p',Name:'Orvix'}]},Selected:1})
      await wait()
      const trigger=reachable('.modelTrigger')
      trigger.click();await wait()
      if(!$('.pickerList.favMode')||$('.pickerSearch,.pickerScroll .accountSwitchRow,.pickerEffort'))throw Error('收藏页混入账号或未预览已展开')
      if(location.hash==='#modelTabsPreview')return
      const hover=async row=>{row.dispatchEvent(new PointerEvent('pointerenter'));await new Promise(r=>setTimeout(r,160))}
      const rows=document.querySelectorAll('.pickerRow')
      await hover(rows[0])
      if(document.querySelectorAll('.pickerLevel').length!==7)throw Error('未显示七档强度')
      const first=rows[0].querySelector('.modelOption')
      first.focus()
      const key=key=>document.activeElement.dispatchEvent(new KeyboardEvent('keydown',{key,bubbles:true,cancelable:true}))
      key('ArrowRight');await wait()
      if(!document.activeElement.matches('.pickerLevel'))throw Error('方向键没有进入强度菜单')
      key('ArrowLeft');await wait()
      if(document.activeElement!==first)throw Error('方向键没有返回模型')
      const before=trigger.textContent
      await hover(rows[1])
      if(trigger.textContent!==before||document.querySelectorAll('.pickerLevel').length!==3)throw Error('悬停提前切换或档位未更新')
      const side=reachable('.pickerEffort').getBoundingClientRect(), main=$('.modelPicker').getBoundingClientRect()
      if(side.right>innerWidth||side.left<0||side.bottom>innerHeight||side.top<0||Math.min(side.right,main.right)-Math.max(side.left,main.left)>4)throw Error('强度面板越界或遮挡模型 '+JSON.stringify([main,side]))
      reachable('.pickerLevel').click();await wait()
      if(trigger.querySelector('.effortBadge')?.textContent!=='Low'||trigger.textContent===before||!$('.pickerLevel[aria-pressed=true]'))throw Error('未联动选取模型和档位')
      reachable('.speedPick').click();await wait()
      if(!$('.modelTrigger .modelFastIcon'))throw Error('速度未切换')
      reachable('.pickerAllTab').click();await wait()
      const search=reachable('.pickerSearch input')
      search.focus();input(search,'no-such-model');await wait()
      if(!$('.pickerEmptyState')||document.activeElement!==search)throw Error('搜索空态或焦点错误')
      input(search,'mini');await wait()
      if(document.querySelectorAll('.modelOption').length!==1)throw Error('搜索结果不匹配')
      reachable('.pickerFavTile').click();await wait()
      if($('.pickerSearch')||!$('.pickerList.favMode'))throw Error('未返回收藏')
      return
    }
    if(location.hash.startsWith('#fullAccess')){
      const model=reachable('.modelTrigger')
      // 模拟祖先建立固定定位包含块，菜单仍应使用视口坐标，聚焦不应滚动对话区。
      const card=model.closest('.composerCard')
      card.style.transform='translateZ(0)'
      const anchor=model.getBoundingClientRect()
      const key=key=>document.activeElement.dispatchEvent(new KeyboardEvent('keydown',{key,bubbles:true,cancelable:true}))
      model.click();await wait()
      const picker=reachable('.modelPicker')
      await Promise.all(picker.getAnimations().map(a=>a.finished))
      const menu=picker.getBoundingClientRect()
      const trigger=model.getBoundingClientRect()
      if(Math.abs(trigger.left-anchor.left)>1||Math.abs(trigger.top-anchor.top)>1||
         Math.abs(menu.left-Math.min(anchor.left,innerWidth-menu.width-8))>1||
         Math.abs(menu.bottom-anchor.top+6)>1)throw Error('模型菜单偏离按钮或导致对话区滚动')
      card.style.transform=''
      reachable('.permissionTrigger').click();await wait()
      if(!document.activeElement.matches('.permissionOptionRow.active'))throw Error('未聚焦当前权限')
      key('Escape');await wait()
      if(document.activeElement!==model)throw Error('权限菜单关闭后焦点未回到模型按钮')
      model.click();await wait()
      reachable('.permissionTrigger').click();await wait()
      if(!document.activeElement.matches('.permissionOptionRow.active'))throw Error('重新打开未恢复权限焦点')
      key('ArrowUp')
      if(document.activeElement!==$('.permissionOptionRow'))throw Error('未从审核移到只读')
      key('ArrowUp')
      if(!document.activeElement.matches('.permissionOptionRow.full'))throw Error('方向键未循环到完全访问')
      document.activeElement.click();await wait()
      if(model.querySelector('.fullAccessShield')||!model.querySelector('.chevIcon')||model.textContent.includes('完全访问')||!model.title.includes('完全访问'))throw Error('完全访问标识错误')
      const row=reachable('.permissionTrigger')
      if(!row.textContent.includes('完全访问')||row.offsetHeight>48)throw Error('菜单权限行显示异常')
      if(location.hash!=='#fullAccessMenu'){
        key('Escape');await wait()
        if(document.activeElement!==model)throw Error('模型菜单关闭后焦点未回到模型按钮')
      }
      return
    }
    if(location.hash.startsWith('#splitPicker')){
      await dragSession(1)
      reachable('.deskSplit>.chatMain .modelTrigger').click();await wait()
      if($('.modelPicker').getBoundingClientRect().top<$('.windowButtons').getBoundingClientRect().bottom)throw Error('模型菜单侵入窗口按钮区域')
      reachable('.pickerRefreshBtn')
      reachable('.modelOption')
      reachable('.permissionTrigger')
      return
    }
    if(location.hash==='#shortTerminal'){
      await click('切换输出面板')
      await click('终端')
      input(box,'第一行\\n第二行\\n第三行\\n第四行');await wait()
      await Promise.all(box.getAnimations().map(a=>a.finished))
      if($('.composerCard').getBoundingClientRect().bottom>$('.dockPanel').getBoundingClientRect().top)throw Error('终端遮挡输入栏')
      for(const selector of ['.sendBtn','.modelTrigger','[aria-label="添加附件"]','.ptyCanvas'])reachable(selector)
      const field=$('.xterm-helper-textarea')
      if(!field||document.activeElement!==field)throw Error('终端没有聚焦')
      box.focus()
      window.refreshTerminalProject=()=>window.receiveWorkspace({Chats,Selected:1,State:{Projects:[{ID:'p',Name:'Orvix'}]}})
      for(let i=0;i<3;i++){
        window.refreshTerminalProject()
        await wait()
      }
      if(field!==$('.xterm-helper-textarea')||document.activeElement!==box||framesSent.filter(f=>f.Project).length!==1)throw Error('工作区刷新重建终端或抢走输入焦点')
      const viewport=$('.xterm-viewport')
      if(getComputedStyle(viewport).backgroundColor!==getComputedStyle($('.ptyCanvas')).backgroundColor)throw Error('终端背景出现黑边')
      field.focus()
      for(const key of ['Tab','ArrowUp','c']){
        field.dispatchEvent(new KeyboardEvent('keydown',{key,keyCode:{Tab:9,ArrowUp:38,c:67}[key],ctrlKey:key==='c',bubbles:true,cancelable:true}))
      }
      if(!['\\t','\\x1b[A','\\x03'].every(d=>framesSent.some(f=>f.Data===d)))throw Error('终端按键未送达')
      if([...document.querySelectorAll('.shellBar button')].some(b=>b.textContent.trim()==='命令'))throw Error('终端工具栏仍显示命令按钮')
      const toggleField=async label=>{
        $('.shellBar').dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,clientX:200,clientY:360}))
        await wait()
        await click(label)
      }
      await toggleField('显示命令输入框')
      if(document.activeElement!==reachable('.ptyCommand'))throw Error('未聚焦命令输入框')
      input($('.ptyCommand'),'echo draft')
      await toggleField('隐藏命令输入框')
      if($('.ptyCommand')||document.activeElement!==field)throw Error('隐藏输入框未恢复终端焦点')
      await toggleField('显示命令输入框')
      if($('.ptyCommand').value!=='echo draft')throw Error('隐藏输入框丢失草稿')
      await click('新建终端')
      if($('.ptyCommand').value)throw Error('终端草稿串到新标签')
      await click('终端 1')
      if($('.ptyCommand').value!=='echo draft'||document.activeElement!==$('.xterm-helper-textarea'))throw Error('切回终端未恢复草稿和焦点')
      if(!$('.xterm-rows').textContent.includes('Orvix 中文 0'))throw Error('切换后终端输出被截断')
      if(framesSent.filter(f=>f.Project).map(f=>f.Slot).join()!=='0,1,0')throw Error('没有按槽位重新连接')
      window.ptySocket.onclose();await wait()
      await click('重新连接')
      if(!$('.xterm-rows').textContent.includes('Orvix 中文 0')||$('.ptyStatus'))throw Error('断线后未恢复')
      window.receiveDesktop({Console:'p',ShellRunning:true,ShellKind:'cmd',Shells:[
        {Key:'cmd',Label:'CMD',Available:true},{Key:'powershell',Label:'PowerShell',Available:true}]})
      await wait()
      const picker=reachable('.shellKind select')
      if(picker.disabled)throw Error('运行中的 CMD 无法切换')
      picker.value='powershell'
      picker.dispatchEvent(new Event('change',{bubbles:true}))
      await wait()
      const opened=framesSent.filter(f=>f.Project).at(-1)
      if(opened.Slot!==2||opened.Shell!=='powershell'||opened.Restart)throw Error('切换 Shell 未独立新建终端')
      await click('终端 1')
      if(picker.value!=='cmd'||$('.ptyCommand').value!=='echo draft')throw Error('切换 Shell 破坏原终端')
      if($('.shellBar .iconBtn,.shellBar .danger,.shellBar .subtleBtn'))throw Error('终端工具栏仍有多余按钮')
      $('.shellBar').dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,clientX:200,clientY:360}))
      await wait()
      for(const label of ['命令历史','收藏当前命令','结束终端'])if(!$('.contextMenu')?.textContent.includes(label))throw Error('缺少'+label)
      await click('命令历史')
      if(document.activeElement!==reachable('.historyHeader input'))throw Error('历史搜索未聚焦')
      document.activeElement.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}))
      await wait()
      await click('查找终端输出')
      input($('.logFilterField'),'中文');await wait()
      if(!$('.paneAgent')||$('.logMetaNum').textContent!=='已匹配')throw Error('终端搜索选区未恢复')
      return
    }
    if(location.hash.startsWith('#fileDrawer')){
      await click('项目文件')
      // 后台窗口可能尚未绘制首帧，等 Vue 完成入场再测量右边界。
      const drawer=$('.fileDrawer')
      if(drawer.classList.contains('drawerRight-enter-active'))await new Promise(resolve=>{
        const observer=new MutationObserver(()=>{
          if(!drawer.classList.contains('drawerRight-enter-active')){observer.disconnect();resolve()}
        })
        observer.observe(drawer,{attributes:true,attributeFilter:['class']})
      })
      if(drawer.getBoundingClientRect().right>innerWidth+.5)throw Error('文件栏超出窗口')
      for(const name of ['收起文件栏','项目文件，刷新目录','筛选文件名'])reachable('[aria-label="'+name+'"]')
      const dir=reachable('.fileTreeRow[aria-expanded]')
      dir.click();await wait()
      if(!drawer.textContent.includes('app.go')||dir.getAttribute('aria-expanded')!=='true'||dir.querySelectorAll('svg').length!==1)throw Error('目录展开异常')
      dir.click();await wait()
      if(drawer.textContent.includes('app.go')||dir.getAttribute('aria-expanded')!=='false')throw Error('目录收起异常')
      const before=fileLists
      await click('项目文件，刷新目录')
      if(fileLists!==before+1||drawer.querySelectorAll('.fileDrawerActions > button').length!==2)throw Error('文件栏标题刷新异常')
      if(location.hash==='#fileDrawerTall'){
        await click('收起文件栏')
        if(fileLists!==before+1||(!drawer.classList.contains('drawerRight-leave-active')&&drawer.isConnected))throw Error('关闭文件栏异常')
        return
      }
      reachable('.fileTreeRow')
      reachable('.sendBtn')
      return
    }
    if(location.hash==='#snip'||location.hash==='#snipNew'){
      const png=sample.toDataURL().split(',')[1]
      input(box,'保留原草稿')
      await click('需求管理')
      await window.receiveScreenshot(png,false)
      await window.receiveScreenshot(png,false)
      await wait()
      if($('.composerInput').value!=='保留原草稿'||document.querySelectorAll('.attachStrip img').length!==2||document.activeElement!==$('.composerInput')||sends.length)throw Error('连续截图未保留草稿或焦点')
      if(location.hash==='#snip')return
      await window.receiveScreenshot(png,true)
      await wait()
      if($('.startSymbol img'))$('.startSymbol img').src=logo
      if($('.composerInput').value||document.querySelectorAll('.attachStrip img').length!==1||document.activeElement!==$('.composerInput')||sends.length)throw Error('新对话截图未隔离草稿')
      return
    }
    if(location.hash==='#replyImage'||location.hash==='#replySmall'){
      const fixture=document.createElement('div')
      fixture.className='mdBody'
      fixture.style.width=location.hash==='#replySmall'?'168px':'600px'
      fixture.innerHTML='<p class="mdP"><span class="chatFigure"><button class="chatPreview"><img></button></span></p>'
      document.body.append(fixture)
      const frame=fixture.querySelector('button'),picture=frame.querySelector('img')
      for(const [w,h] of [[640,1080],[840,390],[64,64]]){
        picture.src='data:image/svg+xml,'+encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="'+w+'" height="'+h+'"/>')
        await picture.decode()
        if(Math.abs(frame.clientWidth-picture.width)>1||Math.abs(picture.width-picture.height*w/h)>2||frame.offsetWidth>fixture.clientWidth||picture.height>360)throw Error('图片框未贴合 '+w+'×'+h+' '+frame.clientWidth+' / '+picture.width+'×'+picture.height)
      }
      fixture.remove()
      input(box,'保留原草稿');await wait()
      const row=$('.chatScroll .msgItem')
      for(const src of [logo,sample.toDataURL()]){
        const link=document.createElement('button'),img=new Image()
        link.className='chatPreview';img.src=src;link.append(img);row.append(link)
      }
      if(location.hash==='#replySmall'){
        const caption=document.createElement('button')
        caption.dataset.imageLink='C:/Temp/demo.png'
        caption.textContent='浅色预览'
        row.querySelector('.chatPreview img').dataset.imagePath=caption.dataset.imageLink
        row.append(caption)
        caption.focus();caption.click()
      }else row.querySelector('.chatPreview img').click()
      await wait()
      const original=$('.lightboxImg').src
      $('.lightboxImg').src='data:image/png,broken'
      for(let i=0;i<10&&!$('.previewRetry');i++)await wait()
      const retry=$('.previewRetry')
      if(!retry||!$('.lightboxVeil [aria-label="添加到对话"]').disabled)throw Error('坏图未提供重试或仍可添加')
      retry.click()
      await wait()
      await $('.lightboxImg').decode()
      if($('.lightboxImg').src!==original||$('.previewRetry')||!document.activeElement.closest('.lightboxVeil'))throw Error('重试未恢复原图或焦点')
      const zoom=async deltaY=>{
        const img=$('.lightboxImg'),r=img.getBoundingClientRect()
        img.dispatchEvent(new WheelEvent('wheel',{deltaY,bubbles:true,cancelable:true,clientX:r.left+r.width/2,clientY:r.top+r.height/2}))
        await wait()
      }
      await zoom(-100)
      if($('.lightboxImg').getBoundingClientRect().width<=$('.lightboxImg').offsetWidth)throw Error('对话图片滚轮未放大')
      await click('下一张')
      if(Math.abs($('.lightboxImg').getBoundingClientRect().width-$('.lightboxImg').offsetWidth)>1)throw Error('切图未重置缩放')
      await zoom(-100);await zoom(100)
      if(!$('.previewScale').textContent.includes('100%'))throw Error('缩小未恢复')
      const add=$('.lightboxVeil [aria-label="添加到对话"]')
      const rect=add.getBoundingClientRect()
      if(!add.contains(document.elementFromPoint(rect.left+rect.width/2,rect.top+rect.height/2)))throw Error('添加按钮被遮挡')
      if(location.hash==='#replySmall')return
      await click('放大')
      add.click();add.click()
      for(let i=0;i<15&&$('.lightboxVeil');i++)await wait()
      const attached=document.querySelectorAll('.attachStrip .attachThumb img')
      if(attached.length!==1||box.value!=='保留原草稿'||sends.length)throw Error('预览图未正确加入草稿')
      await attached[0].decode()
      if(attached[0].naturalWidth!==840||attached[0].naturalHeight!==390)throw Error('添加的不是当前原尺寸图片')
      return
    }
    if(['#paste','#gallery','#gallerySmall','#gallerySave'].includes(location.hash)){
      // 隔离系统剪贴板，验证菜单粘贴与快捷键共用输入框的处理逻辑。
      const png=await new Promise(resolve=>sample.toBlob(resolve))
      let value='修改'
      Object.defineProperty(navigator,'clipboard',{value:{
        readText:async()=>value,
        read:async()=>[new ClipboardItem(value?{'text/plain':new Blob([value],{type:'text/plain'})}:{'image/png':png})]
      }})
      async function paste(){
        box.focus()
        box.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,clientX:250,clientY:300}))
        await wait()
        const button=[...document.querySelectorAll('.ctxItem')].find(b=>b.querySelector('.ctxLabel').textContent==='粘贴')
        button.focus();button.click();await wait()
      }
      input(box,'请检查页面');box.setSelectionRange(1,3)
      await paste()
      if(box.value!=='请修改页面'||box.selectionStart!==3)throw Error('粘贴未替换选区')
      value='';await paste()
      for(let i=0;i<12&&!$('.attachThumb');i++)await wait()
      if(!$('.attachThumb')||box.value!=='请修改页面')throw Error('右键粘贴截图失败')
      if(location.hash!=='#paste'){
        await paste()
        const thumbs=document.querySelectorAll('.attachStrip .attachThumb img')
        if(thumbs.length!==2)throw Error('第二张图片未附加')
        thumbs[1].click();await wait()
        if(!$('.deskArt')||$('.deskPen')||$('.artPosition').textContent.trim()!=='2 / 2')throw Error('未直接打开第二张图片编辑器')
        await click('上一张')
        const canvas=$('#deskCanvas'),width=canvas.getBoundingClientRect().width
        const dialog=$('.deskArt'),tools=dialog.querySelector('header .artTools')
        if(!tools||tools.textContent.trim()||!tools.querySelector('[title="批注"][aria-label="批注"]'))throw Error('预览工具应收进标题栏并保留图标提示')
        if(dialog.scrollWidth>dialog.clientWidth||dialog.scrollHeight>dialog.clientHeight||
          dialog.offsetWidth-width>120||$('.deskDrawing').offsetHeight-canvas.offsetHeight>32)throw Error('图片预览留白过大或发生溢出')
        canvas.dispatchEvent(new WheelEvent('wheel',{bubbles:true,cancelable:true,deltaY:-100}))
        await wait()
        if(canvas.getBoundingClientRect().width<=width)throw Error('滚轮未放大')
        canvas.dispatchEvent(new WheelEvent('wheel',{bubbles:true,cancelable:true,deltaY:100}))
        await wait()
        if(Math.abs(canvas.getBoundingClientRect().width-width)>1)throw Error('滚轮未缩小')
        await click('批注')
        const r=canvas.getBoundingClientRect()
        canvas.dispatchEvent(new PointerEvent('pointerdown',{clientX:r.left+r.width*.24,clientY:r.top+r.height*.45,button:0}))
        await wait();input($('#deskNote'),'调整卡片间距');await wait()
        await click('下一张')
        if($('#deskNote')||$('.artPosition').textContent.trim()!=='2 / 2')throw Error('切换后批注串图')
        $('.deskArt').dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowLeft',bubbles:true}))
        await wait()
        if($('#deskNote')?.value!=='调整卡片间距')throw Error('切图丢失批注')
        if(location.hash==='#gallerySave'){
          const original=thumbs[0].src
          await click('下一张')
          const rect=canvas.getBoundingClientRect()
          canvas.dispatchEvent(new PointerEvent('pointerdown',{clientX:rect.left+rect.width*.7,clientY:rect.top+rect.height*.4,button:0}))
          await wait();input($('#deskNote'),'调整标题');await wait()
          await click('保存修改')
          for(let i=0;i<15&&$('.deskArt');i++)await wait()
          if($('.deskArt')||thumbs[0].src===original||thumbs[1].src===original||thumbs[0].src===thumbs[1].src||
             !box.value.includes('图 1\\n1. 调整卡片间距\\n图 2\\n1. 调整标题'))throw Error('多图保存失败 '+box.value)
        }
        return
      }
      navigator.clipboard.read=async()=>{throw Error('不支持图片读取')}
      value='。';box.setSelectionRange(5,5);await paste()
      if(box.value!=='请修改页面。')throw Error('纯文本粘贴回退失败')
      value='';await paste()
      if(!$('.toastBubble')?.textContent.includes('没有可粘贴'))throw Error('空剪贴板缺少提示')
      return
    }
    if(!promptReads.includes('p'))throw Error('初始化未查询项目暂存')
    if($('button[aria-label="暂存草稿"]'))throw Error('无暂存时仍显示按钮')
    input(box,'保留这段需求');await wait()
    box.dispatchEvent(new KeyboardEvent('keydown',{key:'s',ctrlKey:true,bubbles:true,cancelable:true}));await wait()
    if(box.value)throw Error('未暂存')
    if(!$('button[aria-label="暂存草稿"]'))throw Error('有暂存时未显示按钮')
    await click('暂存草稿')
    $('.deskList .deskRow').click();await wait()
    if(box.value!=='保留这段需求')throw Error('恢复失败')
    await click('暂存草稿')
    if(!$('.deskDialog[open]')||box.value!=='保留这段需求'||stashes.get('p').length!==1)throw Error('恢复后点击图标应只打开列表，不应重复保存或清空输入')
    if(location.hash==='#stash')return
    $('.deskDangerBtn').click();await wait()
    if($('button[aria-label="暂存草稿"]'))throw Error('删除最后一条暂存后未隐藏按钮')
    if($('.deskDialog'))throw Error('删除最后一条暂存后未关闭弹窗')
    if(box.value!=='保留这段需求')throw Error('删除暂存影响了当前草稿')
    if(location.hash==='#snapshotDelete'){
      $('.sessionRow').dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,clientX:120,clientY:235}))
      await wait();await click('删除会话');await wait()
      const opt=$('#confirmDialog[open] input')
      if(!opt||opt.checked||!$('#confirmMessage').textContent.includes('检查服务启动'))throw Error('删除会话未提示快照归属')
      opt.click();$('#confirmCancel').click();await wait()
      if(commands.some(c=>c.Action==='delete'))throw Error('取消时意外删除')
      $('.sessionRow').dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,clientX:120,clientY:235}))
      await wait();await click('删除会话');await wait()
      if($('#confirmDialog[open] input').checked)throw Error('删除复选框没有重置')
      return
    }
    if(location.hash==='#copyID'||location.hash==='#copyMenu'){
      let copied=''
      Object.defineProperty(navigator,'clipboard',{value:{writeText:async text=>{copied=text}}})
      const menu=async i=>{
        document.querySelectorAll('.sessionRow')[i].dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,clientX:120,clientY:235}))
        await wait();if(location.hash!=='#copyMenu')await click('复制 ID')
      }
      if(location.hash==='#copyMenu'){await menu(1);return}
      await menu(0)
      if(copied!=='1')throw Error('当前对话 ID 复制错误')
      await menu(1)
      if(copied!=='2')throw Error('其他对话 ID 复制错误')
      const pasteID=text=>{
        const clipboardData=new DataTransfer()
        clipboardData.setData('text/plain',text)
        return box.dispatchEvent(new ClipboardEvent('paste',{clipboardData,bubbles:true,cancelable:true}))
      }
      if(!pasteID('123456')||!pasteID('版本 2')||!pasteID('1'))throw Error('误拦截普通文本或当前对话')
      if(pasteID(copied))throw Error('粘贴 ID 未引用')
      await wait()
      if(!$('.quoteLink')||box.value!=='保留这段需求'||sends.length)throw Error('粘贴引用影响草稿')
      return
    }
    if(location.hash==='#quote'||location.hash==='#quoteHover'){
      const dataTransfer=new DataTransfer()
      document.querySelectorAll('.sessionRow')[1].dispatchEvent(new DragEvent('dragstart',{bubbles:true,dataTransfer}))
      const drag=(el,type)=>el.dispatchEvent(new DragEvent(type,{bubbles:true,cancelable:true,dataTransfer}))
      drag($('.chatMain'),'dragover');await wait()
      drag(box,'dragover');await wait()
      if($('.deskDropHint')||!$('.composerCard.quoteTarget'))throw Error('输入框拖动提示错误')
      if(location.hash==='#quoteHover')return
      drag(box,'drop')
      await wait()
      if($('.deskDialog,.deskSides,.quoteTarget')||!$('.quoteLink')||box.value!=='保留这段需求'||sends.length)throw Error('拖到输入区没有直接引用')
      return
    }
    if($('button[aria-label="引用其他对话"]'))throw Error('仍有独立引用按钮')
    input(box,'保留这段需求@');await wait()
    const row=[...document.querySelectorAll('.suggestRow')].find(el=>el.textContent.trim()==='引用其他对话')
    if(!row)throw Error('缺少对话引用选项')
    if(location.hash==='#mention')return
    if(location.hash==='#small'){
      input(box,'保留这段需求@对话');await wait()
      box.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}))
    }else row.click()
    await wait()
    if(box.value!=='保留这段需求')throw Error('引用未保留原文')
    $('.deskList .deskRow').click();await wait()
    if(location.hash==='#referenceLive'){
      if(!commands.some(c=>c.Action==='observe'&&c.IDs.includes(2))||!$('.attachStrip [role=status]'))throw Error('未等待实时正文')
      window.receiveWorkspace({Chats:Chats.map(c=>c.ID===2?{...c,Messages:[{User:true,Context:true,Body:'实时内容'}]}:c),Selected:1,State:{Projects:[{ID:'p',Name:'Orvix'}]}})
      await wait()
    }
    if($('.deskDialog')||!$('.quoteLink')?.textContent.includes('检查服务启动')||box.value!=='保留这段需求'||sends.length)throw Error('未直接引用对话或改变了草稿')
    if(location.hash==='#attachmentPreview'||location.hash==='#attachmentPaste'){
      const chip=$('.quoteLink')
      chip.focus();chip.click();await wait()
      const preview=$('.resourcePreview[open]')
      if(!preview?.querySelector('.resourceTitle')?.textContent.includes('检查服务启动')||!preview.contains(document.activeElement))throw Error('快照标题或焦点异常')
      if(!preview.querySelector('.snapshotUser')||!preview.querySelector('table strong')||preview.querySelector('img,.codeRunBtn'))throw Error('快照排版或内容隔离异常')
      const toggle=preview.querySelector('.resourceToggle')
      toggle.click();await wait()
      if(!preview.innerText.includes('**正常**'))throw Error('原文不可读')
      toggle.click();await wait()
      if(!preview.querySelector('table').offsetWidth||preview.scrollWidth>preview.clientWidth+1)throw Error('预览恢复或宽度异常')
      const snapshot=preview.querySelector('.resourceRaw').textContent
      if(/FAKE_ONLY|fake_token|内部维护信息|待审批信息/.test(snapshot)||!snapshot.includes('[已遮盖]'))throw Error('快照未遮盖凭据')
      if(location.hash==='#attachmentPreview')return
      $('.resourcePreview').close();await wait()
      if(document.activeElement!==chip)throw Error('关闭后焦点丢失')
      const data=new DataTransfer()
      data.setData('text/plain','超长粘贴'.repeat(3000))
      box.dispatchEvent(new ClipboardEvent('paste',{clipboardData:data,bubbles:true,cancelable:true}))
      await wait()
      if(box.value!=='保留这段需求'||!$('.attachStrip').textContent.includes('粘贴文本.txt'))throw Error('长文本未转为附件')
      const chipEdit=$('.pasteToggle')
      if(!chipEdit||chipEdit.getAttribute('aria-expanded')!=='false')throw Error('长粘贴应默认折叠')
      chipEdit.click();await wait()
      const edit=$('.pasteEditor')
      if(edit!==document.activeElement||edit.value!=='超长粘贴'.repeat(3000))throw Error('未聚焦完整粘贴正文')
      edit.value='编辑后的附件内容'.repeat(1000)
      edit.dispatchEvent(new Event('input',{bubbles:true}))
      edit.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}))
      await wait()
      if($('.pasteEditor')||document.activeElement!==chipEdit||box.value!=='保留这段需求')throw Error('收起粘贴文本焦点或草稿错误')
      chipEdit.click();await wait()
      if($('.pasteEditor').value!==edit.value)throw Error('重新展开丢失修改')
      $('.pasteEditor').dispatchEvent(new KeyboardEvent('keydown',{key:'s',ctrlKey:true,bubbles:true,cancelable:true}));await wait()
      if(box.value||$('.pasteEditor')||stashes.get('p')[0].Files[1].Text||!stashes.get('p')[0].Files[1].ID)throw Error('暂存粘贴文本错误')
      await click('暂存草稿')
      $('.deskList .deskRow').click();await wait()
      $('.pasteToggle').click();await wait()
      if($('.pasteEditor')?.value!==edit.value)throw Error('暂存恢复丢失粘贴文本')
      const finalText=edit.value+'最终修改'
      input($('.pasteEditor'),finalText);await wait()
      const uploadFetch=window.fetch
      window.fetch=(url,opt)=>String(url).startsWith('/api/chat/attachment?')?Promise.reject(Error('Failed to fetch')):uploadFetch(url,opt)
      $('.sendBtn').click();await wait()
      if(sends.length||$('.pasteEditor')?.value!==finalText||box.value!=='保留这段需求')throw Error('上传失败未保留草稿')
      window.fetch=uploadFetch
      $('.sendBtn').click();await wait()
      const request=JSON.parse(sends.at(-1)).Request
      if(request.Prompt!=='保留这段需求'||request.UploadedFiles.length!==2||request.UploadedFiles[1].Text||!request.UploadedFiles[1].ID||await window.uploads.at(-1).text()!==finalText)throw Error('未发送最新粘贴内容或污染正文')
      return
    }
    if(location.hash==='#reference')return
    if(location.hash==='#referenceLive'){
      $('[aria-label="移除引用"]').click();await wait()
      if($('.quoteLink')||box.value!=='保留这段需求')throw Error('移除引用影响草稿')
      return
    }
    if(location.hash==='#referenceBody'){
      $('.sendBtn').click();await wait()
      const file=JSON.parse(sends.at(-1)).Request.UploadedFiles[0]
      if(file.Text||file.Source!==2||!file.Until||file.Name!=='会话-2'||window.uploads?.length)throw Error('引用应只发送会话标识和范围')
      if($('.sentFiles')?.textContent.trim()!=='@检查服务启动')throw Error('发送中未显示引用标题')
      const {SendID}=JSON.parse(sends.at(-1))
      const Messages=[
        {User:true,Context:true,Label:'你 · 附件 会话-2',Body:'这个对话说了什么'},
        {User:true,Context:true,Label:'你 · 附件 说明.txt、会话-2、会话-3 · Fast 请求',Body:'对比这两段对话'}
      ]
      window.receiveWorkspace({Chats:Chats.map(c=>c.ID===1?{...c,SendID,Messages}:c),ProcessedSend:SendID,Selected:1,State:{Projects:[{ID:'p',Name:'Orvix'}]}})
      await wait()
      const labels=[...document.querySelectorAll('.sentFiles')].map(el=>el.textContent.trim())
      if(labels.join('|')!=='@检查服务启动|说明.txt、@检查服务启动、@校验权限')throw Error('历史引用标题错误 '+labels)
      const history=[...Messages,{User:true,Context:true,Label:'你 · 附件 '+file.Name,UploadedFiles:[file],Body:'查看引用对话'}]
      window.receiveWorkspace({Chats:Chats.map(c=>c.ID===1?{...c,SendID,Messages:history}:c),ProcessedSend:SendID,Selected:1,State:{Projects:[{ID:'p',Name:'Orvix'}]}})
      await wait()
      const chip=$('button.sentQuote')
      if(!chip||chip.textContent.trim()!=='@检查服务启动'||!$('.sentFiles span.sentQuote'))throw Error('会话引用样式丢失')
      chip.focus();chip.click();await wait()
      if(!$('.resourcePreview[open]')?.contains(document.activeElement))throw Error('历史引用预览未聚焦')
      $('.resourcePreview').close();await wait()
      if(document.activeElement!==chip)throw Error('关闭历史引用后焦点丢失')
      const bubble=chip.closest('.userBubble')
      bubble.style.width='124px'
      await wait()
      if(chip.scrollWidth>chip.clientWidth+1||bubble.scrollWidth>bubble.clientWidth+1)throw Error('窄窗口引用溢出')
      bubble.style.width=''
      return
    }
    if(location.hash==='#referenceSend'){
      if(window.historyReads)throw Error('添加引用时提前拉取了历史')
      const refChip=$('.quoteLink')
      refChip.focus();refChip.click();await wait()
      const dialog=$('.resourcePreview[open]')
      if(window.historyReads!==1||!dialog?.innerText.includes('第 125 条消息')||!dialog.innerText.includes('最近一页')||dialog.querySelector('a[download]'))throw Error('引用预览未按需加载')
      dialog.close();await wait()
      if(document.activeElement!==refChip)throw Error('关闭分页预览未恢复焦点')
      $('.sendBtn').click();await wait()
      const req=JSON.parse(sends.at(-1)).Request,ref=req.UploadedFiles[0]
      if(req.Prompt!=='保留这段需求'||ref.Source!==2||ref.Until!==125||window.uploads?.length)throw Error('分页引用不应上传快照')
      return
    }
    if(!$('.attachFileChip'))throw Error('引用未添加')
    async function dragSession(index,cancel=false){
      const dataTransfer=new DataTransfer(),row=document.querySelectorAll('.sessionRow')[index]
      const drag=(el,type)=>el.dispatchEvent(new DragEvent(type,{bubbles:true,cancelable:true,dataTransfer}))
      drag(row,'dragstart');await wait()
      if(drag($('.chatMain'),'dragover'))throw Error('无法拖入分屏')
      await wait()
      if($('.deskDropHint').getBoundingClientRect().left<$('.workspaceStage').getBoundingClientRect().left)throw Error('分屏提示超出工作区')
      if(['#drag','#dragNarrow'].includes(location.hash))return
      if(!cancel)drag($('.chatMain'),'drop')
      drag(row,'dragend');await wait()
      if($('.deskDropHint'))throw Error('拖动提示未清除')
    }
    if($('.composerCard [aria-label="分屏查看对话"]'))throw Error('输入框仍有分屏按钮')
    await dragSession(1,true)
    if(['#drag','#dragNarrow'].includes(location.hash))return
    if($('.deskSides'))throw Error('取消拖动仍然分屏')
    await dragSession(1)
    await dragSession(1)
    if(!$('.deskSides .chatScroll')?.textContent.includes('启动命令'))throw Error('分屏失败')
    if($('.deskSides>section>footer,.sessionSplitAction'))throw Error('仍有分屏操作栏')
    for(const selector of ['.modelTrigger','[aria-label="添加附件"]','.chatCanvas']){
      if(!$('.deskSides '+selector))throw Error('副屏缺少主对话控件 '+selector)
    }
    input($('.deskSides .composerInput'),'副屏独立草稿');await wait()
    if(location.hash==='#split'){
      const pane=$('.deskSides .composerInput')
      const dataTransfer=new DataTransfer()
      document.querySelectorAll('.sessionRow')[2].dispatchEvent(new DragEvent('dragstart',{bubbles:true,dataTransfer}))
      for(const type of ['dragover','drop'])pane.closest('.composerCard').dispatchEvent(new DragEvent(type,{bubbles:true,cancelable:true,dataTransfer}))
      await wait()
      if(!$('.deskSides .quoteLink')?.textContent.includes('校验权限')||document.querySelectorAll('.quoteLink').length!==2||pane.value!=='副屏独立草稿')throw Error('副屏拖入引用归属错误')
      pane.focus()
      pane.blur()
      window.receiveWindowActive(false);await wait()
      window.receiveWindowActive(true);await wait()
      if(document.activeElement!==pane)throw Error('切回窗口未恢复副屏焦点')
    }
    if(location.hash==='#replyPane'){
      const link=document.createElement('button'),img=new Image()
      link.className='chatPreview';img.src=sample.toDataURL();link.append(img)
      $('.deskSides .msgItem').append(link);img.click();await wait()
      await click('添加到对话')
      for(let i=0;i<15&&$('.lightboxVeil');i++)await wait()
      if(!$('.deskSides .attachStrip img')||document.querySelectorAll('.attachStrip img').length!==1||
         box.value!=='保留这段需求'||$('.deskSides .composerInput').value!=='副屏独立草稿'||sends.length)throw Error('图片未添加到来源分屏')
      return
    }
    $('.deskTitle').click();await wait()
    if($('.composerInput').value!=='副屏独立草稿')throw Error('副屏草稿丢失')
    $('.deskTitle').click();await wait()
    if($('.composerInput').value!=='保留这段需求')throw Error('分屏草稿错位')
    if(location.hash==='#split'||location.hash==='#narrow'){
      const rows=document.querySelectorAll('.sessionRow')
      rows[2].click();await wait()
      if($('.deskSides'))throw Error('普通点击把第三个会话带入分屏')
      rows[1].click();await wait()
      const restored=$('.deskSides .composerInput')
      if($('.composerInput').value!=='保留这段需求'||restored?.value!=='副屏独立草稿')throw Error('返回副屏时未按原顺序恢复')
      for(const i of [0,1,1]){
        rows[i].click();await wait()
        if($('.deskSides .composerInput')!==restored)throw Error('侧栏切换重建或交换了分屏')
      }
      return
    }
    if(location.hash==='#paneSend'){
      const pane=$('.deskBody'),field=pane.querySelector('.composerInput')
      pane.querySelector('.modelTrigger').click();await wait()
      if(!pane.querySelector('.permissionTrigger').textContent.includes('审核'))throw Error('既有会话未恢复权限')
      const hydrogen=[...pane.querySelectorAll('.modelOption')].find(el=>el.textContent.includes('Hydrogen'))
      hydrogen.click();await wait()
      const dataTransfer=new DataTransfer()
      dataTransfer.items.add(new File(['副屏附件'],'side.txt',{type:'text/plain'}))
      field.dispatchEvent(new DragEvent('drop',{bubbles:true,cancelable:true,dataTransfer}));await wait()
      if(!pane.querySelector('.attachFileChip')||$('.chatMain:not(.deskBody) .attachStrip')?.textContent.includes('side.txt'))throw Error('附件归属错误')
      const requests=[]
      window.workbenchCommand=async cmd=>{if(cmd.Action==='send')requests.push(cmd)}
      field.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}));await wait()
      const cmd=requests[0],r=cmd?.Request
      if(requests.length!==1||cmd.ID!==2||!cmd.KeepSelection||r.AgyModel!=='gemini-4-hydrogen'||r.Lead!=='Antigravity'||!r.Review||r.Write||r.UploadedFiles?.[0]?.Name!=='side.txt'||r.Prompt!=='副屏独立草稿'||box.value!=='保留这段需求')throw Error('副屏请求参数不匹配 '+JSON.stringify(requests))
      return
    }
    if(location.hash==='#models'){
      $('.deskSides .modelTrigger').click();await wait()
      if(!$('.deskSides .modelPicker')?.textContent.includes('Hydrogen'))throw Error('副屏缺少模型目录')
      const list=$('.deskSides .pickerList')
      const last=list.querySelector('.pickerRow:last-child')
      if(!last||!last.offsetHeight||!list.clientHeight)throw Error('模型列表未显示')
      const gap=list.getBoundingClientRect().bottom-last.getBoundingClientRect().bottom
      if(gap>14)throw Error('短模型列表底部留白过多 '+gap)
      return
    }
    if(location.hash==='#permission'){
      const model=$('.deskSides .modelTrigger')
      model.click();await wait()
      const trigger=$('.deskSides .permissionTrigger')
      if(!trigger.textContent.includes('只读'))throw Error('未保存权限时应保持只读')
      trigger.click();await wait()
      const review=[...document.querySelectorAll('.deskSides .permissionOptionRow')].find(row=>row.textContent.includes('审核'))
      review.click();await wait()
      if(!model.title.includes('审核'))throw Error('副屏权限未应用')
      if(!$('.deskSides .permissionTrigger').textContent.includes('审核'))throw Error('副屏权限未返回主菜单')
      $('.deskSides .permissionTrigger').click();await wait()
      if(!$('.deskSides .pickerPermView'))throw Error('副屏权限菜单不可用')
      return
    }
    if(['#four','#fourNarrow'].includes(location.hash)){
      await dragSession(2);await dragSession(3)
      if(document.querySelectorAll('.deskSides>section').length!==3)throw Error('四会话分屏失败')
      window.receiveDelta(2,'端口已就绪，正在核对返回结果。')
      await wait()
      if(!$('.deskSides .chatScroll').textContent.includes('端口已就绪'))throw Error('分屏未实时更新')
      async function reorder(source,target){
        const dataTransfer=new DataTransfer()
        for(const type of ['dragstart','dragover','drop','dragend']){
          const el=type==='dragstart'||type==='dragend'?source:target
          el.dispatchEvent(new DragEvent(type,{bubbles:true,cancelable:true,dataTransfer,clientY:target.getBoundingClientRect().top+1}))
        }
        await wait()
      }
      await reorder(document.querySelectorAll('.deskTitle')[2],$('.deskSides>section'))
      if($('.deskTitle').textContent!=='整理接口文档')throw Error('副屏排序失败')
      await reorder(document.querySelectorAll('.sessionRow')[3],$('.sessionItem'))
      if(!$('.sessionRow').textContent.includes('整理接口文档'))throw Error('侧栏排序失败')
      if(location.hash==='#fourNarrow'){
        document.querySelectorAll('.deskTitle')[1].click();await wait()
        if(!document.querySelectorAll('.deskSides .composerCard')[1].offsetHeight)throw Error('窄窗未展开')
        return
      }
      const sent=[],original=window.workbenchCommand
      window.workbenchCommand=async cmd=>{sent.push(cmd)}
      const fields=document.querySelectorAll('.deskSides .composerInput')
      input(fields[0],'只发往第四个对话');await wait()
      const data=new DataTransfer()
      data.setData('text/plain','副屏附件'.repeat(1500))
      fields[1].dispatchEvent(new ClipboardEvent('paste',{clipboardData:data,bubbles:true,cancelable:true}))
      await wait()
      $('.deskSides .pasteToggle').click();await wait()
      input($('.deskSides .pasteEditor'),'排队编辑');await wait()
      for(const field of [fields[0],fields[0],fields[1]])field.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}))
      await wait()
      window.workbenchCommand=original
      if(sent.length!==2||sent[0].ID!==4||!sent[0].KeepSelection||sent[0].Request.Prompt!=='只发往第四个对话'||sent[1].ID!==2||sent[1].Action!=='enqueueFollow'||box.value!=='保留这段需求')throw Error('分屏发送路由错误 '+JSON.stringify(sent))
      if(!sent[1].Request.UploadedFiles[0]?.ID||await window.uploads.at(-1).text()!=='排队编辑')throw Error('分屏排队未提交已编辑的粘贴附件')
      const sidePaste=$('.deskSides .pasteEditor').closest('.deskBody')
      if(sidePaste.querySelector('.sendBtn').getBoundingClientRect().bottom>sidePaste.getBoundingClientRect().bottom)throw Error('长粘贴遮挡分屏操作')
      return
    }
    await click('移出分屏')
    window.receiveBrowserState({open:true,tabs:[{id:'a',url:'http://localhost:5173',title:'预览'}],activeTabId:'a'})
    await wait()
    if(!$('.browserPane'))await click('内置调试浏览器')
    await click('网页多点批注')
    if($('#deskCanvas')?.width!==840)await new Promise(resolve=>{
      const observer=new MutationObserver(()=>{if($('#deskCanvas')?.width===840){observer.disconnect();resolve()}})
      observer.observe(document.body,{subtree:true,childList:true,attributes:true})
    })
    for(let i=0;i<2;i++){
      const canvas=$('#deskCanvas'),r=canvas.getBoundingClientRect()
      canvas.dispatchEvent(new PointerEvent('pointerdown',{clientX:r.left+r.width*(i?.52:.19),clientY:r.top+r.height*(i?.62:.4),button:0}))
      await wait();input($('#deskNote'),i?'调整按钮间距':'标题加粗');await wait()
    }
    if(location.hash==='#markup')return
    await click('放入草稿')
    if(!$('.attachStrip img'))await new Promise(resolve=>{
      const observer=new MutationObserver(()=>{if($('.attachStrip img')||$('.deskDialog footer button:enabled')){observer.disconnect();resolve()}})
      observer.observe(document.body,{subtree:true,childList:true,attributes:true})
    })
    if(!$('.composerInput').value.includes('2. 调整按钮间距')||!$('.attachStrip img'))throw Error('批注未附加 '+$('.deskDialog footer')?.textContent)
    $('.attachStrip img').click();await wait();await click('关闭面板')
    if(sends.length)throw Error('意外调用模型')
  }
  check().then(()=>{if(!document.title.startsWith('ERROR'))document.title='CHECK_OK'}).catch(e=>document.title='ERROR '+e.message)
  </script>`)
  for(const [name,size] of [
    ['sidebarColors','900,690'],['motion','900,690'],['reducedMotion','900,690'],
    ['projectEnv','1040,790'],['projectEnvSmall','560,660'],
    ['geminiPreview','570,700'],['geminiHY','570,700'],['peerCodex','1280,800'],['peerCodexSmall','540,680'],
    ['sideChat','1380,820'],['sideChatSmall','640,600'],
    ['hubCatalog','1240,840'],['hubCatalogSmall','560,690'],
    ['browserEmpty','1400,820'],['browserLayout','1400,820'],['browserLayoutSmall','850,720'],
    ['browserChats','1400,820'],['browserChatsSmall','850,720'],['browserChatsLost','1100,720'],
    ['frame','1150,810'],
    ['focus','1000,760'],
    ['windowClose','1000,760'],['localUpdate','1000,760'],['handoff','1100,850'],['handoffConfirm','800,690'],
    ['remoteSettingsWorker','900,760'],['remoteSettingsPhone','900,720'],['remoteSettingsTail','900,720'],['remoteSettingsTailSmall','560,690'],['remoteSettingsTailError','560,640'],
    ['remoteSettingsAccount','900,720'],['remoteSettingsInstall','560,690'],['remoteSettingsLinked','900,720'],['remoteSettingsStart','900,720'],['remoteSettingsTransfer','900,720'],['remoteSettingsQR','900,720'],['remoteSettingsDark','560,640'],['remoteSettings','900,720'],['remoteSettingsSmall','560,640'],['settingsSmall','560,610'],['settings','1120,795'],['hubSmall','560,610'],['hub','1120,795'],['historyFindSmall','540,600'],
    ['automation','1110,740'],['automationInspect','1110,740'],['automationSmall','540,650'],
    ['chatDocs','1280,760'],['htmlDemo','1280,760'],['htmlDemoSmall','540,640'],
    ['linkMenu','900,650'],
    ['services','1210,790'],['servicesFind','590,690'],['servicesTable','1120,720'],['fileLine','1050,730'],['historyFind','1120,720'],
    ['sentImages','710,710'],['sendReply','1150,810'],['collapse','1150,810'],
    ['claudeChild','1440,820'],['claudeChildSmall','570,660'],['codexChild','1440,820'],['codexChildSmall','570,660'],['childrenSingle','1280,760'],['childrenIdle','1440,820'],['childrenList','1440,820'],['children','1440,820'],['childrenSmall','570,660'],['typography','1360,840'],['searchReply','1200,920'],
    ['keyRejected','480,600'],['favoriteEffort','950,720'],['profileFavorites','480,600'],['modelTabs','950,720'],['modelTabsSmall','480,600'],['fullAccess','900,690'],['fullAccessMenu','570,620'],
    ['splitPicker','640,540'],['splitPickerWide','720,540'],['shortTerminal','640,480'],['fileDrawer','640,480'],['fileDrawerTall','680,720'],['fileDrawerWide','1320,800'],
    ['snip','1180,800'],['snipNew','760,740'],['replyImage','1280,840'],['replySmall','570,700'],['replyPane','1360,850'],['gallery','1280,840'],['gallerySmall','570,700'],['gallerySave','1060,760'],['paste','1060,760'],['paneSend','1440,900'],['permission','1240,820'],['models','1440,900'],['fourNarrow','720,800'],['four','1440,920'],['drag','1120,760'],['dragNarrow','720,800'],['snapshotDelete','820,710'],['uploadSwitch','1100,750'],['attachmentLink','900,720'],['attachmentPreview','620,720'],['attachmentPaste','960,760'],['referenceBody','960,760'],['referenceSend','960,760'],['referenceLive','620,760'],['reference','960,760'],['mention','960,760'],['split','1440,900'],['verification','1150,810'],['chat','1150,810'],['markup','1280,840'],['small','610,760'],['narrow','720,800'],['quoteHover','720,760'],['copyMenu','900,760'],['copyID','720,760'],['quote','1060,760'],['stash','1060,760']]){
    if(process.env.ORVIX_DESK_CASES&&!process.env.ORVIX_DESK_CASES.split(',').includes(name))continue
    const shot=path.join(dir,name+'.png')
    // 私有管道等待真实图片解码与编码，不依赖浏览器虚拟时钟。
    const child=spawn(exe,['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking','--disable-sync','--remote-debugging-pipe',...(['modelTabsSmall','markup','servicesFind','automationSmall','hubSmall','settingsSmall','remoteSettingsInstall','remoteSettingsDark','handoffConfirm'].includes(name)?['--force-dark-mode']:[]),'--user-data-dir='+path.join(dir,'profile-'+name),'about:blank'],{windowsHide:true,stdio:['ignore','ignore','ignore','pipe','pipe']})
    let seq=0,buffer='',sessionId
    const calls=new Map()
    child.stdio[4].setEncoding('utf8').on('data',data=>{
      const parts=(buffer+data).split('\0');buffer=parts.pop()
      for(const line of parts){const msg=JSON.parse(line);calls.get(msg.id)?.(msg);calls.delete(msg.id)}
    })
    function request(method,params={}){
      return new Promise((resolve,reject)=>{
        const id=++seq
        const timer=setTimeout(()=>reject(Error(method+' timeout')),12000)
        calls.set(id,msg=>{clearTimeout(timer);msg.error?reject(Error(msg.error.message)):resolve(msg.result)})
        child.stdio[3].write(JSON.stringify({id,method,params,sessionId})+'\0')
      })
    }
    try{
      const {targetId}=await request('Target.createTarget',{url:'about:blank'})
      sessionId=(await request('Target.attachToTarget',{targetId,flatten:true})).sessionId
      const [width,height]=size.split(',').map(Number)
      await request('Emulation.setDeviceMetricsOverride',{width,height,deviceScaleFactor:name==='browserLayoutSmall'?1.25:1,mobile:false})
      if(name==='reducedMotion')await request('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]})
      await request('Page.navigate',{url:require('node:url').pathToFileURL(html).href+'#'+name})
      let status=''
      for(let i=0;i<100&&!status;i++){
        await new Promise(r=>setTimeout(r,100))
        status=(await request('Runtime.evaluate',{expression:'document.title'})).result.value
      }
      if(status==='CHECK_OK')await request('Runtime.evaluate',{expression:`new Promise(r=>{if(!document.querySelector('.toast,.chatToast'))return r();setTimeout(r,2900)})`,awaitPromise:true})
      if(name==='sideChatSmall'&&status==='CHECK_OK'){
        const evaluate=async expression=>(await request('Runtime.evaluate',{expression,awaitPromise:true,returnByValue:true})).result.value
        const [x,y]=await evaluate("(()=>{const r=document.querySelector('.msgItem.isAgent .mdBody p').getBoundingClientRect();return [r.left+12,r.top+8]})()")
        for(const clickCount of [1,2])for(const type of ['mousePressed','mouseReleased']){
          await request('Input.dispatchMouseEvent',{type,x,y,button:'left',clickCount})
        }
        assert.ok(await evaluate("wait().then(()=>!!document.querySelector('.sideAsk:popover-open') && !!getSelection().toString())"),'双击后侧聊提问或选词丢失')
      }
      if(['split','children','childrenSmall'].includes(name)&&status==='CHECK_OK'){
        // 从分隔条边缘按下，验证首帧跟手、连续移动和松手后的定位。
        const grip=async()=> (await request('Runtime.evaluate',{expression:"document.querySelector('.deskGrip').getBoundingClientRect().left"})).result.value
        const start=await grip()
        const mouse=(type,dx)=>request('Input.dispatchMouseEvent',{type,x:start+1+dx,y:300,button:'left',buttons:type==='mouseReleased'?0:1,clickCount:1})
        await mouse('mousePressed',0)
        for(const dx of (name==='childrenSmall'?[2,24,12,0]:[2,36,-42,0])){
          await mouse('mouseMoved',dx)
          await request('Runtime.evaluate',{expression:'new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(()=>r(0))))',awaitPromise:true})
          const moved=(await grip())-start
          console.log({dx,moved})
          assert.ok(Math.abs(moved-dx)<1.1,`鼠标移动 ${dx}px，分隔条移动 ${moved}px`)
        }
        await mouse('mouseReleased',0)
        await mouse('mouseMoved',30)
        assert.ok(Math.abs(await grip()-start)<1.1)
        if(name!=='split'){
          await mouse('mousePressed',0);await mouse('mouseMoved',20);await mouse('mouseReleased',20)
          await request('Runtime.evaluate',{expression:"document.querySelector('.deskGrip').dispatchEvent(new MouseEvent('dblclick',{bubbles:true}))"})
          assert.ok(Math.abs(await grip()-start)<1.1,'双击未恢复子代理分屏宽度')
        }
      }
      if(name==='frame'&&status==='CHECK_OK'){
        const mouse=(type,x,y,buttons,clickCount=1)=>request('Input.dispatchMouseEvent',{type,x,y,button:'left',buttons,clickCount})
        const press=async(x,y,count=1,dx=0)=>{
          await mouse('mousePressed',x,y,1,count)
          if(dx)await mouse('mouseMoved',x+dx,y,1)
          await mouse('mouseReleased',x+dx,y,0,count)
        }
        await press(100,20,1,2)
        await press(100,20,1,20)
        await press(100,20)
        await press(100,20,2)
        for(const selector of ['[aria-label="最大化"]','[aria-label="最小化"]','.windowCornerResize.left']){
          const {result}=await request('Runtime.evaluate',{expression:`(()=>{const r=document.querySelector('${selector}').getBoundingClientRect();return [r.x+r.width/2,r.y+r.height/2]})()`,returnByValue:true})
          await press(...result.value)
        }
        const {result}=await request('Runtime.evaluate',{expression:'window.frameOps',returnByValue:true})
        assert.deepEqual(result.value,[{op:'drag'},{op:'toggle'},{op:'toggle'},{op:'minimize'},{op:'resize',dir:'topLeft'}])
      }
      if(name==='shortTerminal'&&status==='CHECK_OK'){
        const evaluate=async expression=>(await request('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true})).result.value
        const [x,y]=await evaluate("(()=>{const r=document.querySelector('.xterm-rows>div').getBoundingClientRect();return [r.x+1,r.y+r.height/2]})()")
        const mouse=(type,dx,buttons)=>request('Input.dispatchMouseEvent',{type,x:x+dx,y,button:'left',buttons,clickCount:1})
        await mouse('mousePressed',0,1)
        await mouse('mouseMoved',32,1)
        await evaluate('refreshTerminalProject();wait()')
        await mouse('mouseReleased',32,0)
        assert.ok(await evaluate("wait().then(()=>document.activeElement.matches('.xterm-helper-textarea') && !!document.querySelector('.paneAgent'))"),'刷新打断鼠标选区')
      }
      fs.writeFileSync(shot,Buffer.from((await request('Page.captureScreenshot')).data,'base64'))
      if(name==='htmlDemoSmall'&&status==='CHECK_OK'){
        const evaluate=async expression=>(await request('Runtime.evaluate',{expression,returnByValue:true})).result.value
        for(const width of [821,820]){
          await request('Emulation.setDeviceMetricsOverride',{width,height,deviceScaleFactor:1,mobile:false})
          await request('Runtime.evaluate',{expression:'wait()',awaitPromise:true})
          assert.equal(await evaluate("document.querySelector('.workspace').inert"),width<=820)
        }
        for(const type of ['keyDown','keyUp'])await request('Input.dispatchKeyEvent',{type,key:'Tab',code:'Tab',windowsVirtualKeyCode:9})
        assert.equal(await evaluate("document.activeElement.getAttribute('aria-label')"),'关闭交互预览')
        for(const type of ['keyDown','keyUp'])await request('Input.dispatchKeyEvent',{type,key:'Escape',code:'Escape',windowsVirtualKeyCode:27})
        assert.equal(await evaluate("!document.querySelector('.demoPane')&&document.activeElement.textContent.trim()==='打开完整交互演示'"),true)
      }
      if(name==='replySmall'&&status==='CHECK_OK'){
        for(let i=0;i<9;i++){
          for(const type of ['keyDown','keyUp'])await request('Input.dispatchKeyEvent',{type,key:'Tab',code:'Tab',modifiers:i===8?8:0,windowsVirtualKeyCode:9})
          assert.ok((await request('Runtime.evaluate',{expression:"!!document.activeElement.closest('.lightboxVeil')"})).result.value,'图片预览焦点越界')
        }
      }
      if(name==='replySmall'&&status==='CHECK_OK'){
        for(const type of ['keyDown','keyUp'])await request('Input.dispatchKeyEvent',{type,key:'Escape',code:'Escape',windowsVirtualKeyCode:27})
        assert.ok((await request('Runtime.evaluate',{expression:"document.activeElement.matches('[data-image-link]')"})).result.value,'预览关闭未恢复焦点')
      }
      if(name==='stash'&&status==='CHECK_OK'){
        const evaluate=async expression=>(await request('Runtime.evaluate',{expression,returnByValue:true})).result.value
        const clickAt=async(x,y)=>{
          for(const type of ['mousePressed','mouseReleased'])await request('Input.dispatchMouseEvent',{type,x,y,button:'left',clickCount:1})
        }
        const [x,y]=await evaluate("(()=>{const r=document.querySelector('.deskDialog').getBoundingClientRect();return [r.left+16,r.top+16]})()")
        await clickAt(x,y)
        assert.equal(await evaluate("!!document.querySelector('.deskDialog[open]')"),true,'点击内部留白误关暂存')
        await clickAt(10,100)
        assert.equal(await evaluate("!!document.querySelector('.deskDialog')"),false,'点击外部未关闭暂存')
        const click=async selector=>{
          const result=await request('Runtime.evaluate',{expression:`(async()=>{document.querySelector('${selector}').click();await wait()})()`,awaitPromise:true})
          assert.ok(!result.exceptionDetails,result.exceptionDetails?.exception.description)
        }
        await evaluate("stashes.get('p').push({ID:'second',Text:'另一条',At:Date.now(),Count:0})")
        await click('[aria-label=暂存草稿]')
        await click('.deskList .deskRow')
        assert.match(await evaluate("document.querySelector('.deskError')?.textContent||''"),/请先暂存或清空当前输入/)
        await evaluate("window.savedFetch=window.fetch;window.fetch=(url,opt)=>String(url).startsWith('/api/prompts')?Promise.reject(Error('模拟删除失败')):savedFetch(url,opt)")
        await click('.deskDangerBtn')
        await evaluate("window.fetch=savedFetch")
        assert.equal(await evaluate("document.querySelectorAll('.deskDangerBtn').length"),2,'删除失败后应保留列表')
        await click('.deskDangerBtn')
        assert.equal(await evaluate("document.querySelectorAll('.deskDangerBtn').length"),1,'仍有暂存时应保留弹窗')
        await click('.deskDangerBtn')
        assert.equal(await evaluate("!!document.querySelector('.deskDialog, [aria-label=暂存草稿]')"),false,'删除最后一条暂存后未关闭')
        assert.equal(await evaluate("document.activeElement.matches('.composerInput')"),true,'删空后未回到输入框')
        assert.equal(await evaluate("document.activeElement.value"),'保留这段需求','删除暂存影响了当前输入')
      }
      if(name==='chat'&&status==='CHECK_OK'){
        const evaluate=async expression=>(await request('Runtime.evaluate',{expression,returnByValue:true})).result.value
        const [x,y]=await evaluate("(()=>{const r=document.querySelector('.sessionItem.active .sessionRow').getBoundingClientRect();return [r.x+12,r.y+r.height/2]})()")
        for(const type of ['mouseMoved','mousePressed','mouseReleased']){
          await request('Input.dispatchMouseEvent',{type,x,y,button:'left',clickCount:1})
        }
        await request('Input.dispatchMouseEvent',{type:'mouseMoved',x:400,y:300})
        const visible="document.querySelector('.sessionItem.active .sessionActions').checkVisibility({opacityProperty:true})"
        assert.equal(await evaluate(visible),false,'鼠标移开后操作按钮仍挤占会话标题')
        for(const type of ['keyDown','keyUp'])await request('Input.dispatchKeyEvent',{type,key:'Tab',code:'Tab',windowsVirtualKeyCode:9})
        assert.equal(await evaluate(visible+" && document.activeElement.matches('.sessionActions button')"),true,'Tab 未显示并聚焦会话操作')
      }
      console.log(shot)
      assert.equal(status,'CHECK_OK')
    }finally{sessionId=undefined;await request('Browser.close').catch(()=>child.kill())}
    assert.ok(fs.statSync(shot).size>1000)
  }
})
