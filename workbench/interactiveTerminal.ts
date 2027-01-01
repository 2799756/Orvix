import type { Terminal, ITheme } from '@xterm/xterm'
import type { SearchAddon } from '@xterm/addon-search'
import { ref, shallowRef, watch, getCurrentScope, onScopeDispose, nextTick } from 'vue'
import { confirmAction } from './confirm'

// esbuild 内联依赖，首次打开终端时再初始化需要 DOM 的模块。
declare function require(id:'@xterm/xterm'):typeof import('@xterm/xterm')
declare function require(id:'@xterm/addon-fit'):typeof import('@xterm/addon-fit')
declare function require(id:'@xterm/addon-search'):typeof import('@xterm/addon-search')

type Target = {Project:string; WorktreeDir:string; Slot:number; Shell:string}
type Callbacks = {
  target:()=>Target
  ready:(kind:string)=>void
  ended:()=>void
  find:()=>void
  notify:(message:string)=>void
}

export function createInteractiveTerminal(cb:Callbacks) {
  const host = shallowRef<HTMLElement>()
  const status = ref('')
  const online = ref(false)
  const selected = ref('')
  const commandOpen = ref(false)
  const matches = ref('')
  let term:Terminal|undefined, search:SearchAddon|undefined, socket:WebSocket|undefined
  let dispose = ()=>{}
  let pending = ''
  let current = ''
  const key = () => {
    const {Project,WorktreeDir,Slot}=cb.target()
    return JSON.stringify([Project,WorktreeDir,Slot])
  }
  function send(data:string) {
    if (!online.value || socket?.readyState!==WebSocket.OPEN) return false
    if (data.length>60000 || socket.bufferedAmount>512*1024) {
      cb.notify('终端输入过长或繁忙，请分段重试')
      return false
    }
    socket.send(JSON.stringify({Data:data}))
    return true
  }
  function connect(restart=false) {
    dispose()
    const el=host.value
    const target=cb.target()
    if (!el || !target.Project) return
    current=key()
    status.value='正在连接…'
    const {Terminal}=require('@xterm/xterm')
    const {FitAddon}=require('@xterm/addon-fit')
    const {SearchAddon}=require('@xterm/addon-search')
    const x=term=new Terminal({cursorBlink:true,scrollback:5000,allowProposedApi:false,
      fontFamily:'Consolas, "Microsoft YaHei Mono", monospace',lineHeight:1.18,
      minimumContrastRatio:4.5, rightClickSelectsWord:false})
    const fit=new FitAddon()
    x.loadAddon(fit)
    const finder=search=new SearchAddon()
    x.loadAddon(finder)
    x.open(el)
    function layout(){
      if (!el || el.clientHeight < 24 || el.clientWidth < 80) return
      const style=getComputedStyle(el)
      const theme:ITheme={background:style.backgroundColor,foreground:style.color,cursor:style.color}
      x.options.theme=theme
      x.options.fontSize=parseFloat(style.fontSize)
      const size=fit.proposeDimensions()
      if(size && size.cols>=8 && size.rows>=1) x.resize(Math.min(size.cols,600), Math.min(size.rows,300))
    }
    layout()
    const ro=new ResizeObserver(layout)
    ro.observe(el)
    const mo=new MutationObserver(layout)
    mo.observe(document.documentElement,{attributes:true,attributeFilter:['style','data-theme','data-palette','class']})
    const ws=socket=new WebSocket('ws://'+location.host+'/api/terminal')
    ws.binaryType='arraybuffer'
    const resize=()=>{if(online.value && ws.readyState===WebSocket.OPEN) ws.send(JSON.stringify({Cols:x.cols,Rows:x.rows}))}
    x.onResize(resize)
    x.onSelectionChange(()=>{selected.value=x.getSelection()})
    x.onData(data=>{
      if(online.value) send(data)
      else if(status.value==='正在连接…' && pending.length+data.length<=60000) pending+=data
    })
    x.attachCustomKeyEventHandler(e=>{
      if (!(e.ctrlKey||e.metaKey)||e.altKey) return true
      const k=e.key.toLowerCase()
      if(k==='f'){
        if(e.type==='keydown'){e.preventDefault(); e.stopPropagation();cb.find()}
        return false
      }
      if(k==='c' && x.hasSelection()){
        if(e.type==='keydown'){
          e.preventDefault()
          void navigator.clipboard.writeText(x.getSelection()).catch(()=>cb.notify('复制失败'))
        }
        return false
      }
      return k!=='v'
    })
    const paste=async(e:ClipboardEvent)=>{
      const data=e.clipboardData?.getData('text/plain') || ''
      e.preventDefault()
      e.stopImmediatePropagation()
      if (/[\r\n\x1b]/.test(data) && !await confirmAction('粘贴到终端','包含换行或控制符，可能立即执行命令。确认粘贴？',true)) return
      if(term===x && online.value) x.paste(data)
    }
    el.addEventListener('paste',paste,true)
    ws.onopen=()=>ws.send(JSON.stringify({...target,Cols:x.cols,Rows:x.rows,Restart:restart}))
    ws.onmessage=e=>{
      if(typeof e.data!=='string'){x.write(new Uint8Array(e.data));return}
      const msg=JSON.parse(e.data)
      if(msg.shell){
        if(msg.running===false) {status.value='终端已结束';cb.ended();return}
        online.value=true
        status.value=''
        cb.ready(msg.shell)
        resize()
        if(pending){
          if(msg.shell===target.Shell) send(pending)
          else cb.notify('当前 Shell 类型不匹配，命令未执行')
          pending=''
        }
      }else {
        status.value=msg.error||'终端已结束'
        online.value=false
        if(msg.ended) cb.ended()
      }
    }
    ws.onclose=()=>{
      if(!status.value || status.value==='正在连接…') status.value='终端连接已断开'
      online.value=false
      if(pending) cb.notify('连接未就绪，命令未执行')
      pending=''
    }
    dispose=()=>{
      ws.onopen=ws.onmessage=ws.onclose=null
      ws.close()
      ro.disconnect()
      mo.disconnect()
      el.removeEventListener('paste',paste,true)
      x.dispose()
      term=search=socket=undefined
      online.value=false
      selected.value=matches.value=status.value=pending=current=''
    }
    if (!el.closest('.logGrid.split') || el.closest('.shellPane')?.contains(document.activeElement)) x.focus()
  }
  // 直接监听 shallowRef 会强制触发多源回调，项目快照刷新时也会重建终端并抢焦点。
  watch([()=>host.value,key],()=>{if(host.value) connect();else dispose()}, {flush:'post'})
  if(getCurrentScope()) onScopeDispose(()=>dispose())
  async function execute(line:string){
    const id=key()
    await nextTick()
    if(current!==id || !term || pending || (online.value && term.buffer.active.type==='alternate')) return false
    if(online.value) return send(line+'\r')
    if(status.value!=='正在连接…') connect(true)
    pending=line+'\r'
    return true
  }
  function find(text:string,regex:boolean,caseSensitive:boolean,prev=false) {
    if (!search) return
    if (!text) {term?.clearSelection();matches.value='';return}
    try{
      const opts={regex,caseSensitive}
      const found=prev?search.findPrevious(text,opts):search.findNext(text,opts)
      matches.value=found?'已匹配':'未找到'
    } catch {matches.value='表达式无效'}
  }
  return {host,online,status,selected,commandOpen,matches,connect,execute,find,
    focus:()=>term?.focus(), clear:()=>term?.clear()}
}
