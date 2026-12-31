const {test}=require('node:test')
const assert=require('node:assert/strict')
const {execFileSync}=require('node:child_process')
const fs=require('node:fs')
const os=require('node:os')
const path=require('node:path')
const {pathToFileURL}=require('node:url')

test('局域网主屏幕自动重连和一次输入配对',()=>{
  const browser=[process.env.PROGRAMFILES,process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(root=>['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p=>path.join(root,p))).find(p=>fs.existsSync(p))
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'orvix-lan-'))
  execFileSync(process.execPath,[path.join(__dirname,'build.cjs')])
  for(const file of ['mobile.js','mobile.css'])fs.copyFileSync(path.join(__dirname,'../assets',file),path.join(dir,file))
  const mock=()=>{
    Object.defineProperty(navigator,'standalone',{value:true})
    const pins=[],authorized=!!location.search
    let count=0,started=0
    window.fetch=async(url,init)=>{
      if(url.endsWith('/pair')){
        pins.push(JSON.parse(init.body).invite)
        return Response.json({paired:true})
      }
      const headers={'X-Orvix-LAN':'1','X-Orvix-Pairing':'pin'}
      if(!authorized&&!pins.length)return new Response(null,{status:401,headers})
      return Response.json({host:'PC',project:'测试',csrf:'test'},{headers})
    }
    window.EventSource=class{
      addEventListener(name,cb){
        if(name!=='snapshot')return
        queueMicrotask(()=>{
          cb({data:'[]'})
          if(++count===1){started=performance.now();this.onerror()}
          else document.title=pins.join(',')+'|'+Math.round(performance.now()-started)
        })
      }
      close(){}
    }
    if(!authorized)setTimeout(()=>{
      const field=document.querySelector('#m-pair-invite')
      if(!field||field.inputMode!=='numeric'||document.body.innerText.includes('相机'))return
      field.value='01234567'
      field.dispatchEvent(new Event('input',{bubbles:true}))
    },500)
  }
  const preview=path.join(dir,'lan.html')
  fs.writeFileSync(preview,'<!doctype html><meta charset="utf-8"><link rel="stylesheet" href="mobile.css"><div id="app"></div><script>('+mock+')()</script><script src="mobile.js"></script>')
  console.log(preview)
  for(const query of ['?authorized','']){
    const html=execFileSync(browser,['--headless=new','--disable-gpu','--no-first-run','--user-data-dir='+path.join(dir,'profile'),'--virtual-time-budget=3000','--dump-dom',pathToFileURL(preview).href+query+'#invite=stale'],{windowsHide:true,encoding:'utf8',timeout:30000,stdio:['ignore','pipe','pipe']})
    const [pin,delay]=(html.match(/<title>(.*?)<\/title>/)?.[1]||'').split('|')
    assert.equal(pin,query?'':'01234567')
    assert.ok(Number(delay)<500,'首次重连等待 '+delay+' ms')
  }
})

test('手机工作台筛选、草稿隔离、新建、停止和配对',()=>{
  const browser=[process.env.PROGRAMFILES,process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(dir=>['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p=>path.join(dir,p))).find(p=>fs.existsSync(p))
  assert.ok(browser,'未找到 Chrome 或 Edge')
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'orvix-mobile-'))
  execFileSync(process.execPath,[path.join(__dirname,'build.cjs'),'--demo'])
  const demo=fs.readFileSync(path.join(__dirname,'../../build/Orvix-Mobile.html'),'utf8')
  const preview=path.join(dir,'preview.html')
  const checks=async()=>{
    const el=selector=>document.querySelector(selector)
    const click=async selector=>{if(!el(selector))throw Error('缺少按钮 '+selector);el(selector).click();await Promise.resolve()}
    const input=async(selector,text)=>{
      const field=el(selector)
      field.value=text
      field.dispatchEvent(new Event('input',{bubbles:true}))
      await Promise.resolve()
    }
    const check=(value,step)=>{if(!value)throw Error(step)}
    check(!el('.feature, .summary, .foot'),'首页出现多余内容')
    check(el('nav .m-filter-chip'),'首页缺少状态筛选')
    const fabRect=el('.m-fab')?.getBoundingClientRect()
    const headRect=el('.headline')?.getBoundingClientRect()
    check(fabRect&&headRect&&fabRect.top>headRect.bottom+200,'新建按钮应位于右下角悬浮区域')
    await click('.search')
    const filters=el('nav')
    filters.style.width='320px'
    check(filters.scrollWidth<=filters.clientWidth,'窄屏筛选项未完整显示')
    filters.style.width=''
    await click('.m-filter-chip:nth-child(2)')
    check(document.querySelectorAll('.m-session-card').length===2,'运行中筛选')
    await input('input','不存在')
    await click('.m-empty button')
    await click('.search')
    await click('.m-session-card')
    await click('[aria-label="查找消息"]')
    await input('.message-find input','券')
    check(el('.message-find output').textContent==='1/2','消息查找计数错误')
    await click('[aria-label="下一条匹配消息"]')
    check(el('article.assistant.find-hit'),'未定位下一条')
    if(CSS.highlights)check(CSS.highlights.get('message-match')?.size,'没有高亮回复中的关键词')
    await input('.message-find input','找不到这条')
    check(el('.message-find output').textContent==='无结果','未提示空结果')
    check(!CSS.highlights?.has('message-match'),'空结果仍保留上次高亮')
    await click('[aria-label="关闭查找"]')
    await click('article.user .body')
    await click('.msg-reuse')
    check(el('textarea').value.includes('优惠券'),'未填入原消息')
    await input('textarea','保留追问')
    await click('article.user .body')
    await click('.msg-reuse')
    check(el('textarea').value.startsWith('保留追问\n'),'复用消息覆盖了已有草稿')
    await input('textarea','保留追问')
    await click('article.assistant .body')
    check(el('.msg-reuse')?.textContent==='引用回复','助手消息没有引用入口')
    await click('.msg-reuse')
    check(el('textarea').value.startsWith('保留追问\n> 有多张可用券')&&el('textarea').value.endsWith('\n\n'),'引用未保留原草稿或换行')
    await input('textarea','保留追问')
    check(Object.values(sessionStorage).includes('保留追问'),'没有保存本标签页文字草稿')
    await click('.m-back-btn')
    check(el('.m-session-card.waiting .draft-tag')&&document.querySelectorAll('.draft-tag').length===1,'草稿标记未隔离')
    await click('.m-title-row button')
    check(!el('textarea').value,'草稿串到新会话')
    await input('textarea','新任务')
    await click('.model-trigger')
    check(el('.model-choice[aria-current=true]').dataset.modelId==='codex','新任务未选择默认模型')
    await input('.model-search input','工作账号')
    check(document.querySelectorAll('.model-choice').length===2,'跨供应商搜索账号')
    await click('[data-model-id=work]')
    await click('[data-effort=xhigh]')
    await click('[data-mode=full]')
    check(el('[data-mode=full][aria-checked=true]'),'未选中完全访问')
    await click('[data-mode=auto]')
    await click('[data-group="Claude Code"]')
    await click('[data-model-id=opus]')
    await click('[data-effort=max]')
    await click('[data-model-id=opus] + .model-star')
    await click('[data-group="收藏"]')
    check(el('[data-model-id=opus][aria-current=true]'),'收藏或选择状态丢失')
    await click('[data-group="Antigravity"]')
    await click('[data-model-id=neon]')
    await click('[data-effort=xhigh]')
    await click('[data-group="Codex"]')
    await click('[data-model-id=work]')
    check(el('[data-effort=xhigh]').getAttribute('aria-checked')==='true','没有记住账号的推理强度')
    await click('[data-mode=full]')
    await click('.model-close')
    check(el('.model-trigger').textContent.includes('完全访问'),'发送前未显示完全访问')
    check(el('textarea').value==='新任务'&&el('.model-trigger').textContent.includes('超高'),'切换丢失草稿或强度')
    await click('.m-form-footer button')
    await click('.model-trigger')
    check(el('[data-model-id=work][aria-current=true]')&&el('[data-mode=full][aria-checked=true]'),'续聊必须继承模型和权限')
    await click('.model-close')
    window.confirm=()=>true
    check(!el('.statusline'),'详情页不应出现多余状态栏')
    check(el('.reply .m-stop-pill'),'运行中停止按钮应位于输入栏内')
    check(el('.m-process')&&!el('.m-process').open,'执行过程应默认收起')
    await click('.m-process summary')
    check(el('.m-process').open,'运行中无法展开步骤')
    await click('.m-stop-pill')
    check(!el('.m-stop-pill')&&el('.reply .m-composer-btn'),'停止后未切回发送按钮')
    check(!el('.m-process').open,'停止后未收起执行过程')
    await click('.m-process summary')
    check(el('.m-process').open && el('.m-process li').textContent.includes('检查任务内容'),'不能回看执行过程')
    await click('.m-back-btn')
    await click('.m-title-row button')
    await click('.model-trigger')
    check(el('[data-model-id=work][aria-current=true]')&&el('[data-mode=auto][aria-checked=true]'),'新任务应记住模型并默认允许写入')
    await click('.model-close')
    await click('.m-back-btn')
    await click('.m-session-card.waiting')
    check(el('textarea').value==='保留追问','原会话草稿丢失')
    await click('.m-composer-btn')
    check(el('.m-stop-pill'),'追问未发送')
    check(!Object.values(sessionStorage).includes('保留追问'),'已发送的文字草稿未清除')
    await click('.m-back-btn')
    check(!el('.draft-tag'),'发送后仍显示草稿标记')
    await click('.m-session-card:nth-child(3)')
    await click('.changes-link')
    check(el('.patches pre')?.textContent.includes('append'),'无法预览变更')
    window.dispatchEvent(new PopStateEvent('popstate'))
    await Promise.resolve()
    check(!el('.patches')&&el('#messages'),'系统返回应先退出变更视图回到对话')
    await click('#messages article .body')
    check(el('.msg-copy-btn'),'轻点消息未出现复制按钮')
    await click('.msg-copy-btn')
    check(!el('.msg-copy-btn'),'点击复制后未收起复制按钮')
    window.dispatchEvent(new PopStateEvent('popstate'))
    await Promise.resolve()
    check(el('.m-fab'),'系统返回应从详情回到任务列表')
    await click('.m-host-trigger')
    await click('.m-btn-danger-ghost')
    await input('#m-pair-invite','demo')
    await click('.m-btn-block')
    check(el('.m-session-card'),'演示配对失败')
    document.title='MOBILE_OK'
  }
  fs.writeFileSync(preview,demo.replace('</body>',()=>'<script>('+checks+')().catch(e=>document.title=String(e))</script></body>'))
  const html=execFileSync(browser,['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking','--user-data-dir='+path.join(dir,'profile'),'--dump-dom',pathToFileURL(preview).href],{windowsHide:true,encoding:'utf8',timeout:30000,stdio:['ignore','pipe','pipe']})
  assert.equal(html.match(/<title>(.*?)<\/title>/)?.[1],'MOBILE_OK')
})

test('正式手机入口按主机授权发送模型选择，模型下线时保留草稿',()=>{
  const browser=[process.env.PROGRAMFILES,process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(root=>['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p=>path.join(root,p))).find(p=>fs.existsSync(p))
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'orvix-pick-'))
  execFileSync(process.execPath,[path.join(__dirname,'build.cjs')])
  const app=path.join(dir,'mobile.js')
  fs.copyFileSync(path.join(__dirname,'../assets/mobile.js'),app)
  const mock=()=>{
    window.pairRequests=[]
    const agy=window.agyCase=location.search==='?agy'
    window.catalog={default:'a',models:['a','b'].map(id=>({id,agent:location.search==='?claude'?'Claude Code':'Codex',name:id,account:'测试',efforts:['low','high'],default:'low'}))}
    if(agy)window.catalog.models=[{id:'a',agent:'Antigravity',name:'gemini-helium',account:'anti1',efforts:['high'],default:'high',modes:['read','review','accept-edits','full']}]
    window.fetch=async(url,init)=>{
      if(url.endsWith('/pair')){
        window.pairRequests.push(JSON.parse(init.body).invite)
        return {ok:true,json:async()=>({paired:true})}
      }
      if(url.endsWith('bootstrap')&&!window.pairRequests.length)return {ok:false,status:401}
      if(url.endsWith('bootstrap'))return {ok:true,status:200,json:async()=>({canWrite:true,images:true,allowWrite:agy,allowFull:agy,host:'PC',project:'测试',catalog:structuredClone(window.catalog),csrf:'test'})}
      if(url.endsWith('commands')){
        window.sent=JSON.parse(init.body)
        if(window.acceptSend)return {ok:true,status:200,json:async()=>({id:'42'})}
        return {ok:false,status:400,json:async()=>({error:'模型已停用'})}
      }
      throw Error('意外请求 '+url)
    }
    window.EventSource=class{
      constructor(url){this.detail=url.includes('session=42')}
      addEventListener(name,cb){
        if(name!=='snapshot')return
        const summary={id:'42',title:'新会话',status:'运行中',canControl:true,messages:[]}
        if(this.detail)window.detailSnapshot=selection=>cb({data:JSON.stringify([{...summary,selection,messages:[{role:'user',text:window.sent.text,time:'10:00'}]}])})
        else queueMicrotask(()=>cb({data:JSON.stringify(window.acceptSend?[summary]:[])}))
      }
      close(){}
    }
  }
  const check=async()=>{
    const el=s=>document.querySelector(s)
    const tick=async()=>{for(let i=0;i<25;i++)await Promise.resolve()}
    const click=async s=>{if(!el(s))throw Error(s+' '+document.body.innerText.slice(0,100));el(s).click();await tick()}
    await tick()
    await click('.m-title-row button')
    if(window.pairRequests.join(',')!=='test-invite'||location.hash)throw Error('扫码后未自动配对或重复提交')
    if(window.agyCase){
      el('textarea').value='检查项目'
      el('textarea').dispatchEvent(new Event('input',{bubbles:true}))
      await click('.model-trigger')
      if(!el('[data-mode="accept-edits"][aria-checked=true]'))throw Error('自动编辑未默认选中')
      await click('.model-close')
      await click('.m-form-footer button')
      if(window.sent?.selection?.mode!=='accept-edits')throw Error('自动编辑未随请求发送')
      await click('.model-trigger')
      await click('[data-mode=full]')
      await click('.model-close')
      await click('.m-form-footer button')
      if(window.sent?.selection?.mode!=='full')throw Error('完全访问被覆盖')
      document.title='PICK_OK'
      return
    }
    if(!el('.photo-add')||!el('input[type=file][multiple]'))throw Error('缺少图片入口')
    const photo=document.createElement('canvas')
    photo.width=photo.height=20
    const bytes=Uint8Array.from(atob(photo.toDataURL().split(',')[1]),c=>c.charCodeAt(0))
    const dt=new DataTransfer()
    dt.items.add(new File([bytes],'截图.png',{type:'image/png'}))
    el('textarea').dispatchEvent(new ClipboardEvent('paste',{clipboardData:dt,bubbles:true,cancelable:true}))
    for(let i=0;i<100&&!el('.photo-item');i++)await new Promise(resolve=>setTimeout(resolve,10))
    if(!el('.photo-item')||el('.m-form-footer button').disabled)throw Error('粘贴图片后无法单独发送')
    await click('.photo-item button')
    await click('.photo-preview button')
    await click('.m-form-footer button')
    if(window.sent?.text!==''||!window.sent?.images?.length||!el('.photo-item'))throw Error('纯图片发送异常')
    el('textarea').value='保留此草稿'
    el('textarea').dispatchEvent(new Event('input',{bubbles:true}))
    await click('.model-trigger')
    if(!el('[data-write=true]').disabled)throw Error('越权写入')
    await click('[data-model-id=b]')
    await click('[data-effort=high]')
    await click('.model-close')
    await click('.m-form-footer button')
    if(window.sent?.text!=='保留此草稿'||!window.sent?.images?.[0]?.startsWith('data:image/png;base64,')||!el('.photo-item'))throw Error('图片发送或失败保留异常')
    await click('.photo-remove')
    if(el('.photo-item'))throw Error('未移除图片')
    const choice=window.sent?.selection
    if(choice?.id!=='b'||choice.effort!=='high'||choice.write!==false)throw Error('请求与选择不一致')
    window.catalog.models.pop()
    await click('.model-trigger')
    await click('.model-refresh')
    await click('.model-close')
    if(!el('.model-error')||!el('.m-form-footer button').disabled||el('textarea').value!=='保留此草稿')throw Error('失效模型未拦截或草稿丢失')
    await click('.model-trigger')
    await click('[data-model-id=a]')
    await click('.model-close')
    if(el('.m-form-footer button').disabled)throw Error('重选后没有恢复发送')
    window.acceptSend=true
    await click('.m-form-footer button')
    if(!window.detailSnapshot)throw Error('发送后未进入会话详情')
    if(el('.model-error'))throw Error('详情尚未返回时误报：'+el('.model-error').innerText)
    if(el('.m-empty.compact'))throw Error('详情尚未返回时误显示空会话')
    if(!el('.model-trigger.is-loading'))throw Error('未展示模型加载状态')
    window.detailSnapshot(window.sent.selection)
    await tick()
    if(el('.model-error,.model-trigger.is-loading')||!el('.model-trigger'))throw Error('详情返回后模型状态错误')
    window.detailSnapshot({...window.sent.selection,id:'offline'})
    await tick()
    if(!el('.model-error'))throw Error('真实失效模型未提示')
    document.title='PICK_OK'
  }
  const preview=path.join(dir,'pick.html')
  fs.writeFileSync(preview,'<!doctype html><meta charset="utf-8"><div id="app"></div><script>('+mock+')()</script><script src="mobile.js"></script><script>window.addEventListener("pageshow",()=>('+check+')().catch(e=>document.title=String(e)))</script>')
  for(const query of ['', '?agy','?claude']){
    const html=execFileSync(browser,['--headless=new','--virtual-time-budget=5000','--disable-gpu','--no-first-run','--disable-background-networking','--user-data-dir='+path.join(dir,'profile'),'--dump-dom',pathToFileURL(preview).href+query+'#invite=test-invite'],{windowsHide:true,encoding:'utf8',timeout:30000,stdio:['ignore','pipe','pipe']})
    assert.equal(html.match(/<title>(.*?)<\/title>/)?.[1],'PICK_OK')
  }
})

test('手机端多项目切换、持久化恢复、增量重连、单次执行审批与异步隔离',()=>{
  const browser=[process.env.PROGRAMFILES,process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(root=>['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p=>path.join(root,p))).find(p=>fs.existsSync(p))
  assert.ok(browser,'未找到 Chrome 或 Edge')
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'orvix-mobile-v2-'))
  execFileSync(process.execPath,[path.join(__dirname,'build.cjs')])
  fs.copyFileSync(path.join(__dirname,'../assets/mobile.js'),path.join(dir,'mobile.js'))
  fs.copyFileSync(path.join(__dirname,'../assets/mobile.css'),path.join(dir,'mobile.css'))
  const mock=()=>{
    const projectList=[{id:'p1',name:'Orvix'},{id:'p2',name:'Storefront'}]
    const catalogs={
      p1:{default:'m1',models:[{id:'m1',agent:'Codex',name:'GPT-5.5',account:'主账号',efforts:['low','high'],default:'high'}]},
      p2:{default:'m2',models:[{id:'m2',agent:'Claude Code',name:'Sonnet',account:'工作',efforts:['medium','high'],default:'medium'}]},
    }
    const baseSessions={
      p1:[
        {id:'10',title:'执行命令审批测试',project:'Orvix',status:'待回复',summary:'等待审批',time:'14:30',version:'v10',canControl:true,writes:true,approvalId:'ap-1',approval:'执行命令：go test ./...',questions:[],hasChanges:true,messages:[{role:'user',text:'跑一下单测',time:'14:29'},{role:'assistant',text:'[nodes.txt](D:/Project/nodes.txt) 说明.md [表格](report.xlsx) ![图](pic.png) data.zip [二进制](file.bin)\n\n```text\nvless://sample@example.org:443?token=demo\n```'}],selection:{id:'m1',effort:'high',write:true}},
        {id:'11',title:'普通问答会话',project:'Orvix',status:'待回复',summary:'等待回答',time:'14:20',version:'v11',canControl:true,writes:false,approvalId:'q-1',approval:'等待回答',questions:['是否保留旧配置？'],messages:[{role:'user',text:'更新配置',time:'14:19'}],selection:{id:'m1',effort:'high',write:false}},
      ],
      p2:[
        {id:'20',title:'商店结算优化',project:'Storefront',status:'已完成',summary:'已完成优化',time:'13:10',version:'v20',canControl:true,writes:false,hasChanges:false,messages:[{role:'user',text:'优化结算',time:'13:00'},{role:'assistant',text:'已完成优化',time:'13:10'}],selection:{id:'m2',effort:'medium',write:false}},
      ],
    }
    window.__log={fetches:[],streams:[],commands:[]}
    window.__pendingSlowChanges=null
    const delay=window.setTimeout.bind(window)
    window.setTimeout=(fn,ms,...args)=>{
      if(ms===35000)window.__expireStream=fn
      return delay(fn,ms,...args)
    }
    window.__checks=0
    window.__sources=[]
    window.EventSource=class MockES{
      constructor(url){
        this.url=url
        this.listeners={}
        this.closed=false
        window.__log.streams.push(url)
        window.__sources.push(this)
        const u=new URL(url,'https://mock.local')
        const proj=u.searchParams.get('project')||'p1'
        const sess=u.searchParams.get('session')||''
        const cur=u.searchParams.get('cursor')||''
        queueMicrotask(()=>{
          if(this.closed)return
          if(cur){
            this.emit('delta',{
              remove:[],
              upsert:[{...baseSessions[proj][0],status:'运行中',approvalId:'',approval:'',summary:'继续执行中',messages:[...baseSessions[proj][0].messages,{role:'assistant',text:'增量重连恢复的输出',time:'14:35'}]}],
              order:baseSessions[proj].map(s=>s.id)
            },String(Number(cur)+1))
          }else{
            const rows=structuredClone(baseSessions[proj])
            this.emit('snapshot',rows,proj==='p1'?(sess?'20':'10'):'30')
          }
        })
      }
      addEventListener(name,cb){(this.listeners[name]??=[]).push(cb)}
      emit(name,data,lastEventId=''){
        if(this.closed)return
        for(const cb of this.listeners[name]||[])cb({data:JSON.stringify(data),lastEventId})
      }
      triggerError(){if(!this.closed)this.onerror?.()}
      close(){this.closed=true}
    }
    window.fetch=async(url,init)=>{
      window.__log.fetches.push(url)
      const u=new URL(url,'https://mock.local')
      const proj=u.searchParams.get('project')||'p1'
      if(u.pathname==='/remote/v1/bootstrap'){
        if(u.searchParams.get('project')==='revoked'){
          return {ok:false,status:403,json:async()=>({error:'未授权'})}
        }
        return {ok:true,status:200,json:async()=>({
          host:'DeskPC',project:proj==='p2'?'Storefront':'Orvix',projectId:proj,projects:projectList,
          csrf:'csrf-tok',fileDownloads:true,canWrite:true,allowWrite:true,respond:true,approve:true,changes:true,
          services:proj==='p1',logs:proj==='p1',pushKey:'BEl62iUYgUivxIkv69yViEuiBIa-Ib9-SkvMeAtA3LFgDzkrxZJjSgSnfckjBJuBkr3qBUYIHBQFLXYp5Nksh8U',subscribed:false,
          catalog:structuredClone(catalogs[proj])
        })}
      }
      if(u.pathname==='/remote/v1/file'){
        if(proj!=='p1'||!JSON.parse(init.body).path)throw Error('文件路径或项目错误')
        return {ok:true,blob:async()=>new Blob([new Uint8Array([0,255,1])])}
      }
      if(u.pathname==='/remote/v1/commands'){
        const body=JSON.parse(init.body)
        window.__log.commands.push({url,body})
        if(body.action==='send')return Response.json({pending:true},{status:202})
        if(body.action==='stop')return Response.json({error:'轮次已结束'},{status:409})
        return {ok:true,status:200,json:async()=>({id:body.id||'10'})}
      }
      if(u.pathname.startsWith('/remote/v1/operations/')){
        if(!u.pathname.endsWith(window.__log.commands.find(c=>c.body.action==='send').body.requestId))throw Error('查询编号错误')
        return ++window.__checks===1 ? Response.json({pending:true},{status:202}) : Response.json({id:'10'})
      }
      if(u.pathname==='/remote/v1/changes'){
        if(window.__holdChanges){
          return await new Promise(resolve=>{window.__pendingSlowChanges=()=>resolve({ok:true,status:200,json:async()=>[{path:'stale-p1.ts',patch:'+stale'}]})})
        }
        return {ok:true,status:200,json:async()=>[{path:'remote.go',patch:'@@ -1 +1 @@\n-old\n+new'}]}
      }
      if(u.pathname==='/remote/v1/services'){
        return {ok:true,status:200,json:async()=>[{id:'svc1',name:'首选服务',running:true,status:'运行中'}]}
      }
      throw Error('意外请求 '+url)
    }
  }
  const check=async()=>{
    const el=s=>document.querySelector(s)
    const tick=async()=>{for(let i=0;i<30;i++)await Promise.resolve()}
    const click=async s=>{if(!el(s))throw Error('缺少元素 '+s+' | '+document.body.innerText.slice(0,120));el(s).click();await tick()}
    await tick()
    // 1. 验证多项目切换入口收在顶栏、点击可展开底部列表且请求带 ?project=p1
    if(!el('.project-trigger')||el('.project-strip'))throw Error('多项目切换应收入顶栏入口')
    await click('.project-trigger')
    if(document.querySelectorAll('.m-project-chip').length!==2)throw Error('未显示多项目选择列表')
    window.dispatchEvent(new PopStateEvent('popstate'))
    await tick()
    if(el('.project-sheet'))throw Error('系统返回未关闭项目选择面板')
    if(window.__log.streams[0]!=='/remote/v1/events?project=p1')throw Error('首连流未带项目参数 '+window.__log.streams[0])

    // 2. 验证列表 delta 事件更新（追加与排序）
    window.__sources.at(-1).emit('delta',{
      remove:[],
      upsert:[{id:'12',title:'增量新增会话',project:'Orvix',status:'运行中',summary:'刚启动',time:'14:33',version:'v12',canControl:true,writes:false,messages:[]}],
      order:['12','10','11']
    },'11')
    await tick()
    if(document.querySelectorAll('.m-session-card').length!==3)throw Error('列表 delta 未更新')

    // 3. 进入执行审批会话：验证单次执行审批卡片（非问答卡片）并点击允许一次、拒绝、查看差异
    await click('.m-session-card.waiting')
    if(window.__log.streams.at(-1)!=='/remote/v1/events?project=p1&session=10')throw Error('切入详情不应携带旧列表 cursor '+window.__log.streams.at(-1))
    const originalClick=HTMLAnchorElement.prototype.click
    HTMLAnchorElement.prototype.click=function(){window.__download=this.download}
    for(const name of ['nodes.txt','说明.md','report.xlsx','pic.png','data.zip','file.bin']){
      await click('[data-project-file="'+name+'"],[data-local-file$="/'+name+'"]')
      if(window.__download!==name)throw Error(name+' 未下载')
    }
    HTMLAnchorElement.prototype.click=originalClick
    if(!el('[data-copy-code]')?.dataset.copyCode.includes('vless://sample@example.org:443?token=demo'))throw Error('复制内容不完整')
    if(!el('.approval-card')||!el('.approval-detail')?.textContent.includes('go test'))throw Error('未显示单次执行审批卡')
    if(el('.questions textarea'))throw Error('执行审批误显示问答输入框')
    window.confirm=()=>true
    await click('.m-reject-btn')
    const rej=window.__log.commands.at(-1)
    if(rej.url!=='/remote/v1/commands?project=p1'||rej.body.action!=='reject'||rej.body.approvalId!=='ap-1'||rej.body.version!=='v10'||rej.body.id!=='10')throw Error('拒绝命令参数异常 '+JSON.stringify(rej))
    await click('.m-approve-btn')
    const app=window.__log.commands.at(-1)
    if(app.body.action!=='approve'||app.body.approvalId!=='ap-1'||app.body.id!=='10')throw Error('允许命令参数异常 '+JSON.stringify(app))
    await click('.changes-link')
    if(!el('.patches pre')?.textContent.includes('+new'))throw Error('差异查看失败')
    await click('.changes-link')

    // 4. 模拟断线重连：同项目同会话带 cursor=20，接收 delta 增量恢复正文
    const beforeCount=window.__sources.length
    window.__sources.at(-1).triggerError()
    await new Promise(r=>setTimeout(r,2200))
    await tick()
    if(window.__sources.length<=beforeCount)throw Error('断线未自动重连')
    const reconnectedUrl=window.__log.streams.at(-1)
    if(reconnectedUrl!=='/remote/v1/events?project=p1&session=10&cursor=20')throw Error('增量重连未携带正确 cursor '+reconnectedUrl)
    if(!el('#messages')?.textContent.includes('增量重连恢复的输出'))throw Error('delta 增量消息未合入会话')

    const progress=async(live,text,body=live?'':'最终答复')=>{
      const msg={role:'assistant',text:body,live,processKey:live?'live-123':'2',process:[{text,status:live?'running':'done'}]}
      const row={id:'10',title:'检查进度',status:live?'运行中':'已完成',hasChanges:true,messages:[msg]}
      window.__sources.at(-1).emit('delta',{upsert:[row]},'22')
      await tick()
    }
    await progress(true,'检查文件')
    if(!el('.m-process')||el('.m-process').open||el('#messages').innerText.includes('执行中'))throw Error('实时执行过程应默认收起且无占位文案')
    await click('.m-process summary')
    await progress(true,'运行测试')
    if(!el('.m-process').open||!el('.m-process').textContent.includes('运行测试'))throw Error('进度刷新覆盖手动展开或丢失步骤')
    await progress(false,'验证完成')
    if(el('.m-process').open||el('.body')?.textContent!=='最终答复')throw Error('完成后未自动折叠或隐藏了最终答复')
    if(el('.statusline')||document.body.innerText.includes('任务状态已更新'))throw Error('完成后仍显示多余状态栏或状态更新横幅')
    await click('.m-process summary')
    if(!el('.m-process').open||!el('.m-process').textContent.includes('验证完成'))throw Error('无法回看已完成步骤')

    for(const tail of ['','\n-','\n- ','\n- 第二项']){
      await progress(true,'检查输出','- 第一项'+tail)
    }
    if(document.querySelectorAll('.body li').length!==2||!el('.body').textContent.includes('第二项'))throw Error('流式列表未补齐')
    const code='const name = "'+'a'.repeat(80)+'"\n'+'console.log(name)\n'.repeat(19)
    const markdown='## 验证结果\n\n- **已完成** [查看说明](https://example.org)\n- 保留 `name` 字段\n\n| 检查项 | 状态 |\n| --- | --- |\n| 手机端排版 | 通过 |\n\n```js\n'+code
    await progress(true,'检查输出',markdown)
    if(!el('.body h2')||!el('.body li strong')||!el('.body a[href="https://example.org"]')||!el('.body td')||!el('.codeBlock.isCollapsed .tok-kw'))throw Error('流式 Markdown 未正确渲染')
    await progress(true,'检查输出',markdown+'```\n\n结束')
    await click('.codeToggleBtn')
    await progress(true,'检查输出',markdown+'```\n\n结束。<img src=x> ![图片](demo.png)')
    if(el('.codeBlock.isCollapsed,.body img,.codeRunBtn')||el('#messages').scrollWidth>el('#messages').clientWidth)throw Error('流式更新丢失展开状态、加载图片或正文溢出')
    let copied=''
    Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async text=>{copied=text}}})
    await click('.codeCopyBtn')
    if(copied!==code.trimEnd())throw Error('代码复制内容不正确')
    await click('.tableCopyBtn')
    if(!copied.includes('手机端排版\t通过'))throw Error('表格复制内容不正确')
    delete navigator.clipboard
    await progress(false,'检查完成',['| 项目 '.repeat(12)+'|','| --- '.repeat(12)+'|','| 通过 '.repeat(12)+'|'].join('\n'))
    const tableBox=el('.mdTableBlock')
    tableBox.style.maxWidth='280px'
    tableBox.scrollLeft=100
    if(!tableBox.scrollLeft||tableBox.scrollWidth<900)throw Error('窄屏宽表格无法横向滚动')

    const stale=window.__sources.at(-1)
    stale.emit('delta',{upsert:[{id:'10',title:'进展',status:'运行中',version:'old',messages:[
      {role:'assistant',text:'执行中',live:true,process:[{text:'第一步',status:'done'}]},
      {role:'assistant',text:'执行中…',live:true,process:[{text:'第二步',status:'done'}]},
      {role:'assistant',text:'完整答复'}
    ]}]},'23')
    await tick()
    if(document.querySelectorAll('.m-process').length!==1||el('#messages').innerText.includes('执行中')||!el('.body').textContent.includes('完整答复'))throw Error('重复步骤或缺少答复')
    const timeout=window.__expireStream
    stale.emit('heartbeat',{})
    if(timeout===window.__expireStream)throw Error('心跳未续期')
    window.__expireStream()
    await tick()
    if(!stale.closed||window.__log.streams.at(-1).includes('cursor=')||!el('.approval-card')||!el('.bar-stop'))throw Error('静默断流未恢复审批和停止操作')

    const desktopTurn={id:'10',title:'电脑接续',status:'运行中',version:'desktop',canControl:false,writes:true,hasChanges:true,messages:[]}
    window.__sources.at(-1).emit('delta',{upsert:[desktopTurn]},'23')
    await tick()
    if(el('.m-composer-btn'))throw Error('手机不能接管电脑的完全访问任务')
    window.__sources.at(-1).emit('delta',{upsert:[{...desktopTurn,status:'已完成',version:'finished',canControl:true,writes:false,selection:{id:'m1',effort:'high',write:false}}]},'24')
    await tick()
    const reply=el('.reply-wrap textarea')
    if(!reply)throw Error('电脑完成后未恢复手机输入框')
    reply.value='手机继续'
    reply.dispatchEvent(new Event('input',{bubbles:true}))
    await tick()
    await click('.m-composer-btn')
    const follow=window.__log.commands.at(-1).body
    if(follow.action!=='send'||follow.id!=='10'||follow.version!=='finished'||follow.selection?.write!==false||follow.text!=='手机继续')throw Error('手机未以最新轮次只读续聊')

    await new Promise(r=>setTimeout(r,100))
    if(!el('.notice-warn'))throw Error('丢失回执未进入查询状态')
    window.__sources.at(-1).emit('delta',{upsert:[{...desktopTurn,version:'next',canControl:true}]},'25')
    await tick()
    if(el('.m-stop-pill')?.disabled)throw Error('回执核对阻塞了停止')
    await click('.m-stop-pill')
    await new Promise(r=>setTimeout(r,1300))
    if(window.__checks<2||el('.notice-warn')||window.__log.commands.filter(c=>c.body.action==='send').length!==1||window.__log.commands.at(-1).body.action!=='stop'||!el('.approval-card'))throw Error('操作未自动核对或冲突后未恢复')
    // 5. 触发一个慢速 p1 changes 请求后立刻切到 p2：旧订阅关闭、迟到响应被隔离丢弃、不带 cursor
    window.__holdChanges=true
    const oldStream=window.__sources.at(-1)
    await click('.changes-link')
    await click('.m-back-btn')
    await click('.project-trigger')
    await click('.m-project-chip:nth-child(2)')
    if(el('.project-sheet'))throw Error('切换项目后未自动关闭抽屉')
    if(!oldStream.closed)throw Error('切换项目未关闭旧 SSE 订阅')
    window.__pendingSlowChanges?.()
    await tick()
    if(window.__log.streams.at(-1)!=='/remote/v1/events?project=p2')throw Error('切换项目流 URL 异常 '+window.__log.streams.at(-1))
    if(localStorage.getItem('orvix.mobile.project')!=='p2')throw Error('未持久化已选项目')
    if(!el('.m-session-card')?.textContent.includes('商店结算优化'))throw Error('切换项目未刷新会话列表')
    if(el('.patches'))throw Error('旧项目的异步响应污染了新项目')

    // 6. 验证非首选项目 p2 在主机页不暴露首选项目服务，切回 p1 可见服务且保留推送按钮
    await click('.m-host-trigger')
    if(el('.group-card summary')?.textContent.includes('项目服务'))throw Error('非首选项目不应展示服务管理')
    const hostSel=el('.host-project-select')
    hostSel.value='p1'
    hostSel.dispatchEvent(new Event('change',{bubbles:true}))
    await tick()
    if(!document.body.innerText.includes('项目服务'))throw Error('首选项目应展示服务管理')
    document.title='MOBILE_V2_OK'
  }
  const preview=path.join(dir,'v2.html')
  fs.writeFileSync(preview,'<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="mobile.css"><div id="app"></div><script>('+mock+')()</script><script src="mobile.js"></script><script>window.addEventListener("pageshow",()=>('+check+')().catch(e=>document.title=String(e)))</script>')
  const html=execFileSync(browser,['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking','--virtual-time-budget=6000','--user-data-dir='+path.join(dir,'profile'),'--dump-dom',pathToFileURL(preview).href],{windowsHide:true,encoding:'utf8',timeout:30000,stdio:['ignore','pipe','pipe']})
  assert.equal(html.match(/<title>(.*?)<\/title>/)?.[1],'MOBILE_V2_OK')
})

test('手机端兼容 Linux 旧协议（无 projects、projectId、approve 与 catalog，无 cursor）',()=>{
  const browser=[process.env.PROGRAMFILES,process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(root=>['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p=>path.join(root,p))).find(p=>fs.existsSync(p))
  assert.ok(browser,'未找到 Chrome 或 Edge')
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'orvix-mobile-linux-'))
  execFileSync(process.execPath,[path.join(__dirname,'build.cjs')])
  fs.copyFileSync(path.join(__dirname,'../assets/mobile.js'),path.join(dir,'mobile.js'))
  const mock=()=>{
    window.__urls=[]
    window.__sent=[]
    window.EventSource=class{
      constructor(url){
        window.__urls.push(url)
        this.listeners={}
        queueMicrotask(()=>{
          for(const cb of this.listeners.snapshot||[])cb({data:JSON.stringify([{id:'1',title:'Linux 任务',project:'LegacyLinux',status:'已完成',summary:'OK',time:'10:00',version:'v1',messages:[{role:'assistant',text:'OK',time:'10:00'}]}]),lastEventId:''})
        })
      }
      addEventListener(n,cb){(this.listeners[n]??=[]).push(cb)}
      close(){}
    }
    window.fetch=async(url,init)=>{
      window.__urls.push(url)
      if(url==='/remote/v1/bootstrap')return {ok:true,status:200,json:async()=>({host:'linux-box',project:'LegacyLinux',csrf:'c',canWrite:true,allowWrite:false})}
      if(url==='/remote/v1/commands'){
        window.__sent.push(JSON.parse(init.body))
        return {ok:true,status:200,json:async()=>({id:'2'})}
      }
      throw Error('Linux 旧协议收到意外 URL '+url)
    }
  }
  const check=async()=>{
    const el=s=>document.querySelector(s)
    const tick=async()=>{for(let i=0;i<25;i++)await Promise.resolve()}
    const click=async s=>{if(!el(s))throw Error('缺少 '+s);el(s).click();await tick()}
    await tick()
    if(el('.project-trigger')||el('.project-strip'))throw Error('单项目旧协议不应展示项目切换入口')
    if(window.__urls.some(u=>u.includes('project=')||u.includes('cursor=')))throw Error('旧协议不应带 project 或 cursor 参数 '+window.__urls.join(','))
    await click('.m-title-row button')
    if(el('.model-trigger'))throw Error('无 catalog 时不应显示模型选择器')
    el('textarea').value='旧协议新建任务'
    el('textarea').dispatchEvent(new Event('input',{bubbles:true}))
    await tick()
    await click('.m-form-footer button')
    if(!window.__sent.length||'selection' in window.__sent[0])throw Error('无 catalog 时不应发送 selection '+JSON.stringify(window.__sent[0]))
    document.title='LINUX_LEGACY_OK'
  }
  const preview=path.join(dir,'linux.html')
  fs.writeFileSync(preview,'<!doctype html><meta charset="utf-8"><div id="app"></div><script>('+mock+')()</script><script src="mobile.js"></script><script>window.addEventListener("pageshow",()=>('+check+')().catch(e=>document.title=String(e)))</script>')
  const html=execFileSync(browser,['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking','--user-data-dir='+path.join(dir,'profile'),'--dump-dom',pathToFileURL(preview).href],{windowsHide:true,encoding:'utf8',timeout:30000,stdio:['ignore','pipe','pipe']})
  assert.equal(html.match(/<title>(.*?)<\/title>/)?.[1],'LINUX_LEGACY_OK')
})

test('手机端恢复本地已选项目、失权回退、乱序 bootstrap 隔离与无法增量补齐回退 snapshot',()=>{
  const browser=[process.env.PROGRAMFILES,process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(root=>['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p=>path.join(root,p))).find(p=>fs.existsSync(p))
  assert.ok(browser,'未找到 Chrome 或 Edge')
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'orvix-mobile-iso-'))
  execFileSync(process.execPath,[path.join(__dirname,'build.cjs')])
  fs.copyFileSync(path.join(__dirname,'../assets/mobile.js'),path.join(dir,'mobile.js'))
  const mock=()=>{
    const mode=window.__mode=location.hash
    if(mode==='#restore')localStorage.setItem('orvix.mobile.project','p2')
    if(mode==='#revoked')localStorage.setItem('orvix.mobile.project','gone')
    window.__boots=[]
    window.__streams=[]
    window.__sources=[]
    window.__lateBoot=null
    const projects=[{id:'p1',name:'Orvix'},{id:'p2',name:'Storefront'},{id:'p3',name:'Docs'}]
    if(mode==='#chat')projects.push({id:':chat',name:'独立对话'})
    window.EventSource=class{
      constructor(url){
        this.url=url;this.listeners={};this.closed=false
        window.__streams.push(url);window.__sources.push(this)
        const u=new URL(url,'https://mock.local')
        const proj=u.searchParams.get('project')||'p1'
        const cur=u.searchParams.get('cursor')||''
        queueMicrotask(()=>{
          if(this.closed)return
          // 模拟服务端无法按 cursor 补齐时下发完整 snapshot
          const title=cur?'全量补齐快照-'+proj:'任务-'+proj
          for(const cb of this.listeners.snapshot||[]){
            cb({data:JSON.stringify([{id:'1',title,project:proj,status:'已完成',summary:'OK',time:'10:00',version:'v1',messages:[]}]),lastEventId:cur?'99':'10'})
          }
        })
      }
      addEventListener(n,cb){(this.listeners[n]??=[]).push(cb)}
      triggerError(){if(!this.closed)this.onerror?.()}
      close(){this.closed=true}
    }
    window.fetch=async (url,init)=>{
      if(url.includes('/commands')){
        window.__sent={url,body:JSON.parse(init.body)}
        return {ok:true,status:200,json:async()=>({id:'1'})}
      }
      window.__boots.push(url)
      const u=new URL(url,'https://mock.local')
      const proj=u.searchParams.get('project')||''
      if(proj==='gone')return {ok:false,status:403,json:async()=>({error:'已取消授权'})}
      if(proj==='p2'&&window.__slowP2){
        return await new Promise(resolve=>{
          window.__lateBoot=()=>resolve({ok:true,status:200,json:async()=>({host:'PC',project:'Storefront',projectId:'p2',projects,csrf:'c',canWrite:true,allowWrite:false})})
        })
      }
      const chosen=proj||'p1'
      const name=projects.find(p=>p.id===chosen)?.name||'Orvix'
      return {ok:true,status:200,json:async()=>({host:'PC',project:name,projectId:chosen,projects,csrf:'c',canWrite:true,allowWrite:false})}
    }
  }
  const check=async()=>{
    const el=s=>document.querySelector(s)
    const tick=async()=>{for(let i=0;i<30;i++)await Promise.resolve()}
    const click=async s=>{if(!el(s))throw Error('缺少 '+s);el(s).click();await tick()}
    await tick()
    if(window.__mode==='#chat'){
      await click('.new-chat')
      if(el('.bar-project select')?.value!==':chat'||!window.__streams.at(-1).includes('project=%3Achat'))throw Error('未切换至独立对话')
      const input=el('#m-new-prompt')
      input.value='独立草稿'
      input.dispatchEvent(new Event('input'))
      await tick()
      const select=el('.bar-project select')
      for(const id of ['p1',':chat']){
        select.value=id
        select.dispatchEvent(new Event('change'))
        await tick()
        if(input.value!==(id==='p1'?'':'独立草稿'))throw Error('草稿串入其他项目')
      }
      await click('.m-form-footer button')
      if(window.__sent?.url!=='/remote/v1/commands?project=%3Achat'||window.__sent.body.action!=='new'||window.__sent.body.text!=='独立草稿')throw Error('未向独立对话发送')
      document.title='ISO_CHAT_OK'
      return
    }
    if(window.__mode==='#restore'){
      if(window.__boots[0]!=='/remote/v1/bootstrap?project=p2')throw Error('未按本地记录恢复已选项目 '+window.__boots[0])
      if(!el('.m-session-card')?.textContent.includes('任务-p2'))throw Error('恢复项目后未加载对应列表')
      // 模拟断线重连带 cursor=10，服务端回退下发 snapshot
      window.__sources.at(-1).triggerError()
      await new Promise(r=>setTimeout(r,2200))
      await tick()
      if(window.__streams.at(-1)!=='/remote/v1/events?project=p2&cursor=10')throw Error('重连未带 cursor '+window.__streams.at(-1))
      if(!el('.m-session-card')?.textContent.includes('全量补齐快照-p2'))throw Error('服务端回退 snapshot 未覆盖列表')
      // 连续快速切 p1 -> p2(慢) -> p3，p2 迟到响应必须丢弃
      window.__slowP2=true
      await click('.project-trigger')
      await click('.m-project-chip:nth-child(1)')
      await click('.project-trigger')
      el('.m-project-chip:nth-child(2)').click()
      await Promise.resolve()
      await click('.project-trigger')
      await click('.m-project-chip:nth-child(3)')
      window.__lateBoot?.()
      await tick()
      if(localStorage.getItem('orvix.mobile.project')!=='p3'||!el('.m-session-card')?.textContent.includes('任务-p3'))throw Error('迟到的 p2 bootstrap 覆盖了 p3')
      document.title='ISO_RESTORE_OK'
      return
    }
    if(window.__mode==='#revoked'){
      if(window.__boots[0]!=='/remote/v1/bootstrap?project=gone'||window.__boots[1]!=='/remote/v1/bootstrap')throw Error('失权项目未回退默认 bootstrap '+window.__boots.join(','))
      if(localStorage.getItem('orvix.mobile.project')!=='p1'||!el('.m-session-card')?.textContent.includes('任务-p1'))throw Error('回退后未恢复默认首选项目')
      document.title='ISO_REVOKED_OK'
    }
  }
  const preview=path.join(dir,'iso.html')
  fs.writeFileSync(preview,'<!doctype html><meta charset="utf-8"><div id="app"></div><script>('+mock+')()</script><script src="mobile.js"></script><script>window.addEventListener("pageshow",()=>('+check+')().catch(e=>document.title=String(e)))</script>')
  for(const [hash,expected] of [['#chat','ISO_CHAT_OK'],['#restore','ISO_RESTORE_OK'],['#revoked','ISO_REVOKED_OK']]){
    const html=execFileSync(browser,['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking','--virtual-time-budget=6000','--user-data-dir='+path.join(dir,'profile-'+hash.slice(1)),'--dump-dom',pathToFileURL(preview).href+hash],{windowsHide:true,encoding:'utf8',timeout:30000,stdio:['ignore','pipe','pipe']})
    assert.equal(html.match(/<title>(.*?)<\/title>/)?.[1],expected)
  }
})

test('iPhone 新建与追问使用纯文本编辑区，保留中文、换行及分项目草稿',()=>{
  const browser=[process.env.PROGRAMFILES,process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(root=>['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p=>path.join(root,p))).find(p=>fs.existsSync(p))
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'orvix-ios-editor-'))
  execFileSync(process.execPath,[path.join(__dirname,'build.cjs'),'--demo'])
  const demo=fs.readFileSync(path.join(__dirname,'../../build/Orvix-Mobile.html'),'utf8')
  const check=async()=>{
    const el=s=>document.querySelector(s)
    const tick=async()=>{for(let i=0;i<8;i++)await Promise.resolve()}
    const click=async s=>{el(s).click();await tick()}
    await click('.m-title-row button')
    const input=el('#m-new-prompt')
    if(input.contentEditable!=='plaintext-only'||el('.bar-project select'))throw Error('仍使用原生表单控件')
    input.focus()
    input.dispatchEvent(new CompositionEvent('compositionstart'))
    input.textContent='ni'
    input.dispatchEvent(new InputEvent('input',{isComposing:true}))
    await tick()
    if(!el('.m-form-footer button').disabled)throw Error('拼音未确认即提交')
    input.textContent='你好'
    input.dispatchEvent(new CompositionEvent('compositionend'))
    await tick()
    if(el('.m-form-footer button').disabled)throw Error('中文未同步')
    const range=document.createRange()
    range.selectNodeContents(input)
    range.collapse(false)
    getSelection().removeAllRanges()
    getSelection().addRange(range)
    document.execCommand('insertLineBreak')
    document.execCommand('insertText',false,'<b>测试</b>')
    await tick()
    await click('.bar-project')
    await click('.project-option:nth-child(2)')
    if(el('#m-new-prompt').textContent)throw Error('草稿串入另一项目')
    await click('.bar-project')
    await click('.project-option:first-child')
    if(el('#m-new-prompt').innerText!=='你好\n<b>测试</b>'||el('#m-new-prompt b'))throw Error('多行草稿损坏 '+JSON.stringify(el('#m-new-prompt').innerText))
    await click('.m-form-footer button')
    const reply=el('.reply [contenteditable]')
    if(!reply||reply.textContent)throw Error('追问输入区异常')
    reply.focus()
    document.execCommand('insertText',false,'继续追问\n'.repeat(20))
    await tick()
    if(reply.clientHeight>132||reply.scrollHeight<=reply.clientHeight)throw Error('长追问未在输入区内滚动')
    document.execCommand('selectAll')
    document.execCommand('insertText',false,'继续')
    await tick()
    window.confirm=()=>true
    await click('.m-stop-pill')
    await click('.m-composer-btn')
    if(reply.textContent||!document.body.innerText.includes('继续'))throw Error('追问未发送或未清空')
    document.title='IOS_OK'
  }
  const preview=path.join(dir,'ios.html')
  fs.writeFileSync(preview,demo.replace('</body>',()=>'<script>('+check+')().catch(e=>document.title=String(e))</script></body>'))
  const html=execFileSync(browser,['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking','--user-agent=Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15','--user-data-dir='+path.join(dir,'profile'),'--dump-dom',pathToFileURL(preview).href],{windowsHide:true,encoding:'utf8',timeout:30000,stdio:['ignore','pipe','pipe']})
  assert.equal(html.match(/<title>(.*?)<\/title>/)?.[1],'IOS_OK')
})

test('手机端用量入口、额度权限、今日/7天切换、刷新、失败重试、空态、切项目隔离与窄屏排版',()=>{
  const browser=[process.env.PROGRAMFILES,process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(root=>['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p=>path.join(root,p)))
    .concat(['/usr/bin/google-chrome','/usr/bin/chromium','/usr/bin/chromium-browser'])
    .find(p=>fs.existsSync(p))
  assert.ok(browser,'未找到 Chrome 或 Edge')
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'orvix-mobile-usage-'))
  execFileSync(process.execPath,[path.join(__dirname,'build.cjs')])
  fs.copyFileSync(path.join(__dirname,'../assets/mobile.js'),path.join(dir,'mobile.js'))
  fs.copyFileSync(path.join(__dirname,'../assets/mobile.css'),path.join(dir,'mobile.css'))
  const mock=()=>{
    const pad=n=>String(n).padStart(2,'0')
    const dayStr=offset=>{
      const d=new Date()
      d.setDate(d.getDate()+offset)
      return d.getFullYear()+'-'+pad(d.getMonth()+1)+'-'+pad(d.getDate())
    }
    const today=dayStr(0),yesterday=dayStr(-1),older=dayStr(-2)
    const projects=[
      {id:'p1',name:'Orvix'},
      {id:'p2',name:'Storefront'},
      {id:'p_empty',name:'EmptyProj'},
      {id:'p_ro',name:'ReadOnlyProj'},
      {id:'p_off',name:'NoUsageProj'},
    ]
    window.__usageUrls=[]
    window.__failP1=false
    window.__p1Remaining=85.5
    window.__emptyTries=0
    window.__holdP1=false
    window.__releaseP1=null
    window.EventSource=class{
      constructor(){this.listeners={}}
      addEventListener(name,cb){
        (this.listeners[name]??=[]).push(cb)
        if(name==='snapshot')queueMicrotask(()=>cb({data:'[]',lastEventId:'1'}))
      }
      close(){}
    }
    window.fetch=async url=>{
      const u=new URL(url,'https://mock.local')
      const proj=u.searchParams.get('project')||'p1'
      if(u.pathname==='/remote/v1/bootstrap'){
        const name=projects.find(p=>p.id===proj)?.name||'Orvix'
        return {ok:true,status:200,json:async()=>({
          host:'DeskPC',project:name,projectId:proj,projects,csrf:'tok',
          canWrite:proj!=='p_ro',allowWrite:proj!=='p_ro',usage:proj!=='p_off',
        })}
      }
      if(u.pathname==='/remote/v1/usage'){
        window.__usageUrls.push(url)
        if(proj==='p1'){
          if(window.__holdP1){
            return await new Promise(resolve=>{
              window.__releaseP1=()=>resolve({ok:true,status:200,json:async()=>({
                limits:[{agent:'Codex',name:'5 小时',remaining:99,reset:0}],
                days:[{date:today,calls:9,known:9,input:900,output:90,cached:0,total:990}],
              })})
            })
          }
          if(window.__failP1)return {ok:false,status:500,json:async()=>({error:'刷新失败'})}
          return {ok:true,status:200,json:async()=>({
            today: yesterday,
            limits:[
              {agent:'Codex',name:'5 小时',remaining:window.__p1Remaining,reset:Date.now()+75*60000},
              {agent:'Claude Code',name:'7 天',remaining:20,reset:0},
            ],
            days:[
              {date:yesterday,calls:3,known:2,input:100,output:20,cached:10,total:120},
              {date:older,calls:4,known:4,input:1800,output:400,cached:200,total:2200},
            ],
          })}
        }
        if(proj==='p2'){
          return {ok:true,status:200,json:async()=>({
            limits:[{agent:'Antigravity',name:'5 小时',remaining:42,reset:Date.now()+3600000}],
            days:[{date:today,calls:1,known:1,input:700,output:77,cached:50,total:777}],
          })}
        }
        if(proj==='p_empty'){
          if(++window.__emptyTries===1)return {ok:false,status:500,json:async()=>({error:'统计服务暂不可用'})}
          return {ok:true,status:200,json:async()=>({limits:[],days:[]})}
        }
        if(proj==='p_ro'){
          return {ok:true,status:200,json:async()=>({
            limits:[{agent:'Codex',name:'5 小时',remaining:50,reset:0}],
            days:[{date:yesterday,calls:2,known:2,input:500,output:100,cached:0,total:600}],
          })}
        }
        throw Error('意外项目用量请求 '+url)
      }
      throw Error('意外请求 '+url)
    }
  }
  const check=async()=>{
    const el=s=>document.querySelector(s)
    const tick=async()=>{for(let i=0;i<30;i++)await Promise.resolve()}
    const click=async s=>{if(!el(s))throw Error('缺少元素 '+s+' | '+document.body.innerText.slice(0,120));el(s).click();await tick()}
    const selectProj=async id=>{
      const sel=el('.bar-project select')
      if(!sel)throw Error('缺少项目选择器')
      sel.value=id
      sel.dispatchEvent(new Event('change',{bubbles:true}))
      await tick()
    }
    await tick()
    if(!el('.m-usage-btn'))throw Error('bootstrap.usage=true 时未显示用量入口')
    if(window.__usageUrls.length)throw Error('打开用量页前不应预请求用量接口')

    // 1. 打开用量页：验证请求路径、limits 展示、reset=0 不显示重置、7天汇总与每日明细、known 展示
    await click('.m-usage-btn')
    if(window.__usageUrls.at(-1)!=='/remote/v1/usage?project=p1')throw Error('用量请求路径错误 '+window.__usageUrls.at(-1))
    if(document.querySelectorAll('.usage-limit-item').length!==2)throw Error('额度项数量异常')
    if(!el('.usage-limits')?.textContent.includes('85.5%')||!el('.usage-limits')?.textContent.includes('5 小时'))throw Error('未正确展示额度数据')
    if(document.querySelectorAll('.usage-limit-reset').length!==1)throw Error('reset=0 不应渲染重置时间')
    if(!el('.usage-hero-val')?.textContent.includes('2.3K')||!el('.usage-known-note')?.textContent.includes('6/7'))throw Error('7 天汇总或 known 统计异常')
    if(document.querySelectorAll('.usage-day-row').length!==2)throw Error('每日明细应仅渲染已记录日期')

    if(!el('.usage-days')?.innerText.includes('今天')||!el('.usage-days')?.innerText.includes('昨天'))throw Error('日期标签未使用主机日期')

    // 2. 今日 / 近 7 天切换
    await click('[data-range="today"]')
    if(el('.usage-hero-val')?.textContent.trim()!=='120'||!el('.usage-known-note')?.textContent.includes('2/3'))throw Error('今日统计异常 '+el('.usage-stats')?.textContent)
    if(el('.usage-days'))throw Error('今日视图不应显示 7 天每日明细')
    await click('[data-range="7d"]')
    if(!el('.usage-days'))throw Error('切回 7 天未恢复每日明细')

    // 3. 320px 窄屏无横向溢出
    const shell=el('.shell')
    shell.style.width='320px'
    if(el('.bar').scrollWidth>el('.bar').clientWidth)throw Error('窄屏用量顶栏溢出')
    if(el('.usage-view').scrollWidth>el('.usage-view').clientWidth)throw Error('窄屏用量内容溢出')
    shell.style.width=''

    // 4. 刷新失败保留已有数据并支持重试恢复
    window.__failP1=true
    await click('.m-usage-refresh')
    if(!el('.usage-banner')||!el('.usage-limits'))throw Error('刷新失败提示或保留数据异常')
    window.__failP1=false
    window.__p1Remaining=90
    await click('.m-usage-retry')
    if(el('.usage-banner')||!el('.usage-limits')?.textContent.includes('90%'))throw Error('重试刷新未更新数据')

    // 5. 首次加载失败 -> 重试 -> 空数据态
    await selectProj('p_empty')
    if(!el('.usage-error-state')?.textContent.includes('统计服务暂不可用'))throw Error('首次加载失败未显示错误态')
    await click('.m-usage-retry')
    if(!el('.usage-empty-state')?.textContent.includes('暂无用量记录'))throw Error('空数据未显示空态')

    // 6. 无执行权限不显示 limits，且今日无记录时可一键切回近 7 天
    await selectProj('p_ro')
    if(el('.usage-limits'))throw Error('无执行权限不应显示 limits')
    if(!el('.usage-hero-val')?.textContent.includes('600'))throw Error('只读项目未展示 Token 统计')
    await click('[data-range="today"]')
    if(!el('.usage-stats-empty')?.textContent.includes('今日暂无调用记录'))throw Error('今日无记录提示缺失')
    await click('.usage-inline-link')
    if(!el('.usage-days'))throw Error('未能从今日空态切回近 7 天')

    // 7. 切项目防串数据：挂起 p1 慢请求后切至 p2，释放迟到 p1 响应不得覆盖 p2
    window.__holdP1=true
    await selectProj('p1')
    if(!window.__releaseP1)throw Error('未发出待隔离的 p1 用量请求')
    await selectProj('p2')
    if(!el('.usage-limits')?.textContent.includes('Antigravity')||el('.usage-hero-val')?.textContent.trim()!=='777')throw Error('切至 p2 未加载新项目用量')
    window.__releaseP1()
    await tick()
    if(!el('.usage-limits')?.textContent.includes('Antigravity')||el('.usage-limits')?.textContent.includes('Codex')||el('.usage-hero-val')?.textContent.trim()!=='777')throw Error('迟到的 p1 用量响应污染了 p2')

    // 8. 切至未开启 usage 的项目时自动退出用量页并隐藏入口
    window.__holdP1=false
    await selectProj('p_off')
    if(el('.usage-view')||el('.m-usage-btn'))throw Error('未开启 usage 的项目不应停留用量页或显示入口')

    // 9. 切回 p1 验证窄屏首页顶栏与系统返回退出用量页
    await click('.project-trigger')
    await click('.m-project-chip:nth-child(1)')
    if(!el('.m-usage-btn'))throw Error('切回支持 usage 的项目后未恢复入口')
    shell.style.width='320px'
    if(el('.headline').scrollWidth>el('.headline').clientWidth)throw Error('窄屏首页顶栏溢出')
    shell.style.width=''
    await click('.m-usage-btn')
    if(!el('.usage-view'))throw Error('再次打开用量页失败')
    window.dispatchEvent(new PopStateEvent('popstate'))
    await tick()
    if(el('.usage-view')||!el('.m-usage-btn'))throw Error('系统返回未从用量页回到任务列表')
    document.title='USAGE_OK'
  }
  const preview=path.join(dir,'usage.html')
  fs.writeFileSync(preview,'<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="mobile.css"><div id="app"></div><script>('+mock+')()</script><script src="mobile.js"></script><script>window.addEventListener("pageshow",()=>('+check+')().catch(e=>document.title=String(e)))</script>')
  const html=execFileSync(browser,['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking','--virtual-time-budget=6000','--user-data-dir='+path.join(dir,'profile'),'--dump-dom',pathToFileURL(preview).href],{windowsHide:true,encoding:'utf8',timeout:30000,stdio:['ignore','pipe','pipe']})
  assert.equal(html.match(/<title>(.*?)<\/title>/)?.[1],'USAGE_OK')
})
