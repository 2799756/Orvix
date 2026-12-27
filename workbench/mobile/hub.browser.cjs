// Launched by TestHubBrowser with an isolated TLS server and temporary account.
const fs=require('node:fs')
const path=require('node:path')
const os=require('node:os')
const {spawn}=require('node:child_process')
const [origin,pin]=process.argv.slice(2)
const tail=pin==='tail'
if(!(tail?/^http:\/\/127\.0\.0\.1:\d+\/start\/[a-zA-Z0-9]+$/:/^https:\/\/127\.0\.0\.1:\d+$/).test(origin))throw Error('仅允许回环测试')
const browser=[process.env.PROGRAMFILES,process.env['PROGRAMFILES(X86)']].filter(Boolean)
 .flatMap(root=>['Google/Chrome/Application/chrome.exe','Microsoft/Edge/Application/msedge.exe'].map(p=>path.join(root,p))).find(p=>fs.existsSync(p))
const dir=fs.mkdtempSync(path.join(os.tmpdir(),'orvix-hub-'))
console.log(dir)
const child=spawn(browser,['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking','--disable-sync','--remote-debugging-pipe','--user-data-dir='+path.join(dir,'profile'),'--ignore-certificate-errors-spki-list='+pin,'about:blank'],{windowsHide:true,stdio:['ignore','ignore','ignore','pipe','pipe']})
let id=0,buffer='',sessionId
const calls=new Map()
child.stdio[4].setEncoding('utf8').on('data',data=>{
 const parts=(buffer+data).split('\0');buffer=parts.pop()
 for(const line of parts){const msg=JSON.parse(line);calls.get(msg.id)?.(msg);calls.delete(msg.id)}
})
function send(method,params={}){
 return new Promise((resolve,reject)=>{
  const key=++id
  const timer=setTimeout(()=>reject(Error(method+' timeout')),8000)
  calls.set(key,msg=>{clearTimeout(timer);msg.error?reject(Error(msg.error.message)):resolve(msg.result)})
  child.stdio[3].write(JSON.stringify({id:key,method,params,sessionId})+'\0')
 })
}
const evaluate=async expression=>(await send('Runtime.evaluate',{expression,returnByValue:true})).result.value
async function wait(selector){
 for(let i=0;i<60;i++){
  await new Promise(resolve=>setTimeout(resolve,100))
  if(await evaluate('!!document.querySelector('+JSON.stringify(selector)+')').catch(()=>false))return
 }
 throw Error(selector+' '+await evaluate('document.body.innerText.slice(0,150)'))
}
async function shot(name){
 fs.writeFileSync(path.join(dir,name+'.png'),Buffer.from((await send('Page.captureScreenshot')).data,'base64'))
}
async function run(){
 const {targetId}=await send('Target.createTarget',{url:'about:blank'})
 sessionId=(await send('Target.attachToTarget',{targetId,flatten:true})).sessionId
 await send('Emulation.setDeviceMetricsOverride',{width:390,height:760,deviceScaleFactor:1,mobile:true})
 const phone=process.env.ORVIX_TEST_PHONE
 if(phone&&!phone.startsWith(origin+'/connect/phone#'))throw Error('invalid phone test')
 await send('Page.navigate',{url:phone||origin})
 if(tail){
  await wait('main a[href="/h/server/"]')
  await shot('tail-devices')
  await evaluate("document.querySelector('main a').click()")
  await wait('.m-host-trigger .online')
  await shot('tail-workspace')
  await evaluate("document.querySelector('.m-host-trigger').click()")
  await wait('a[href="/"]')
  await evaluate("document.querySelector('a[href=\"/\"]').click()")
  await wait('main a[href="/h/server/"]')
  return
 }
 if(!phone){
 await wait('input[name=user]')
 await shot('login')
 await evaluate("document.querySelector('[name=user]').value='owner';document.querySelector('[name=password]').value='test-only-login';document.querySelector('form').requestSubmit()")
 }
 await wait('article a')
 await shot('hosts')
 if(!phone){
  await wait('.project-chats a')
  await evaluate("document.querySelector('.project-chats a').click()")
  await wait('[aria-label="刷新会话"]')
  await shot('session')
  await send('Page.navigate',{url:origin})
  await wait('article a')
 }
 await evaluate("document.querySelector('article a').click()")
 await wait('.m-host-trigger .online')
 await evaluate("document.querySelector('.m-host-trigger').click()")
 await wait('a[href="/"]')
 if(!await evaluate("document.body.innerText.includes('连接线路')"))throw Error('missing connection status')
 await shot('route')
 await evaluate("document.querySelector('a[href=\"/\"]').click()")
 await wait('article a')
 await evaluate("document.querySelector('article a').click()")
 await wait('.m-host-trigger .online')
 if(phone){
  await wait('.m-session-card')
  await send('Browser.setDownloadBehavior',{behavior:'allow',downloadPath:dir})
  await evaluate("document.querySelector('.m-session-card').click()")
  await wait('[data-project-file="demo.zip"]')
  await evaluate("document.querySelector('.mdFiles summary')?.click()")
  await wait('.projectLink')
  if(!await evaluate("document.querySelector('.projectLink').getClientRects().length"))throw Error('下载链接不可见')
  await shot('files')
  await evaluate("document.querySelector('.projectLink').click()")
  const file=path.join(dir,'demo.zip')
  for(let i=0;i<60&&!fs.existsSync(file);i++)await new Promise(resolve=>setTimeout(resolve,100))
  if(!fs.existsSync(file)||!fs.readFileSync(file).equals(Buffer.from([80,75,0,255,13,10])))throw Error('直连下载内容不一致')
  await evaluate("document.querySelector('.m-back-btn').click()")
  await wait('.m-title-row button')
  await evaluate("document.querySelector('.m-title-row button').click()")
  await wait('#m-new-prompt')
  await evaluate("document.querySelector('textarea').value='browser-test';document.querySelector('textarea').dispatchEvent(new Event('input',{bubbles:true}))")
  await wait('.m-form-footer button:enabled')
  await evaluate("document.querySelector('.m-form-footer button').click()")
  await wait('.m-title-row button')
 }
 await new Promise(resolve=>setTimeout(resolve,3000))
 await wait('.m-host-trigger .online')
 await shot('desktop')
 await evaluate("window.dispatchEvent(new Event('offline'));window.dispatchEvent(new Event('online'))")
 await wait('.m-host-trigger .online')
 await send('Page.navigate',{url:origin})
 await wait('form[action="/connect/logout"] button')
 await evaluate("document.querySelector('form[action=\"/connect/logout\"] button').click()")
 await wait('input[name=user]')
}
run().catch(e=>{console.error(e);process.exitCode=1}).finally(async()=>{sessionId=undefined;await send('Browser.close')})
