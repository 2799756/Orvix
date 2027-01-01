import {computed, getCurrentScope, nextTick, onScopeDispose, reactive, ref, watch} from 'vue'
import {agents} from './types'
import {formatModelName} from './modelNames'
import type {PanelState} from './panel'
import type {createApi} from './api'

type Turn = {Question:string; Answer:string; quote:string; prompt:string; lead:string}
type Side = {open:boolean; model:string; text:string; quote:string; origin:string; index:number; body?:string; turns:Turn[]; pending:string; error:string; request?:AbortController}

export function createSideChat(state:PanelState, api:ReturnType<typeof createApi>, closeChild:()=>void, mainModel:()=>string, offset:()=>number){
  const chats=reactive(new Map<number,Side[]>())
  const sideInput=ref<HTMLTextAreaElement>()
  const sideHistory=ref<HTMLElement>()
  const sideAsk=ref<HTMLButtonElement>()
  const sideModelTrigger=ref<HTMLButtonElement>()
  const sideModelMenu=ref<HTMLElement>()
  const sideModelMenuOpen=ref(false)
  const sideModelOpenBelow=ref(true)
  const sideModelMenuStyle=ref<Record<string,string>>({})
  const canSide=computed(()=>!state.paneID && !state.active.value?.Detached &&
    state.saved.value.some(s=>s.ID===state.current.value && agents.includes(s.Lead) && !s.ParentID && s.Status!=='已归档'))
  const threads=computed(()=>canSide.value ? chats.get(state.current.value) : undefined)
  const side=computed(()=>threads.value?.[0])
  const sideSources=computed(()=>{
    const sources=new Map<number,number>()
    threads.value?.forEach((t,n)=>{
      if(!sources.has(t.index) && t.body!==undefined && t.body===state.active.value?.Messages?.[t.index-offset()]?.Body)
        sources.set(t.index,n)
    })
    return sources
  })
  const sideModels=computed(()=>{
    const s=state.active.value, p=state.channel.packet.value
    if(!s || !p)return []
    if(s.Lead==='Claude Code')return ['sonnet','opus','haiku']
    if(s.Lead==='Antigravity'){
      if(s.AgyProfile && s.AgyProfile!==p.AgyCurrent)return p.AgyAccounts?.find(a=>a.ID===s.AgyProfile)?.Details?.Models || []
      return p.AgyCatalog?.Models || []
    }
    const models=s.Profile ? p.Catalogs?.[s.Profile]?.Models : p.Models
    return (models||[]).map(m=>m.Model)
  })
  const sideModelInvalid=computed(()=>!!(side.value?.model && !sideModels.value.includes(side.value.model)))
  const sideDefaultModel=computed(()=>{
    const s=state.active.value, id=mainModel?.() || ''
    return s && id ? formatModelName(id, s.Lead) : ''
  })
  const sideModelLabel=computed(()=>{
    const item=side.value, s=state.active.value
    if(!item?.model || !s)return '跟随主对话'
    return sideModelInvalid.value ? '模型不可用' : formatModelName(item.model, s.Lead)
  })
  const sideModelTitle=computed(()=>{
    const item=side.value
    if(!item?.model)return sideDefaultModel.value ? `仅切换侧聊模型 · 跟随主对话（${sideDefaultModel.value}）` : '仅切换侧聊模型 · 跟随主对话'
    return `仅切换侧聊模型 · ${sideModelLabel.value}`
  })
  function closeSideModelMenu(restoreFocus=false){
    if(!sideModelMenuOpen.value)return
    sideModelMenuOpen.value=false
    if(restoreFocus)nextTick(()=>sideModelTrigger.value?.focus?.())
  }
  function positionSideModelMenu(){
    nextTick(()=>{
      if(!sideModelMenuOpen.value)return
      const menu=sideModelMenu.value, trigger=sideModelTrigger.value
      const rect=trigger?.getBoundingClientRect?.()
      if(menu && rect){
        if(!menu.matches?.(':popover-open'))try{menu.showPopover?.()}catch{}
        const width=menu.offsetWidth || 248
        const left=Math.max(8, Math.min(rect.left, window.innerWidth - width - 8))
        const buttons=menu.ownerDocument?.querySelector('.windowButtons')?.getBoundingClientRect?.()
        const topInset=Math.max(8, (buttons?.bottom || 0) + 6)
        const footerBottom=trigger?.closest?.('footer')?.getBoundingClientRect?.().bottom || rect.bottom
        const belowAnchor=Math.max(rect.bottom, footerBottom)
        const above=Math.max(0, rect.top - topInset - 6)
        const below=Math.max(0, window.innerHeight - belowAnchor - 14)
        const openBelow=below >= above
        const room=openBelow ? below : above
        sideModelOpenBelow.value=openBelow
        sideModelMenuStyle.value={
          top: openBelow ? belowAnchor + 6 + 'px' : 'auto',
          bottom: openBelow ? 'auto' : window.innerHeight - rect.top + 6 + 'px',
          left: left + 'px',
          maxHeight: Math.min(299, Math.max(120, room)) + 'px',
          transformOrigin: openBelow ? 'top left' : 'bottom left',
        }
      }
      const activeOpt=menu?.querySelector?.<HTMLButtonElement>('.sideModelOption.active:enabled')
        || menu?.querySelector?.<HTMLButtonElement>('.sideModelOption:enabled')
      activeOpt?.focus?.({preventScroll:true})
      activeOpt?.scrollIntoView?.({block:'nearest'})
    })
  }
  function openSideModelMenu(){
    if(!side.value || side.value.request)return
    if(sideModelMenuOpen.value){
      positionSideModelMenu()
      return
    }
    sideModelMenuOpen.value=true
    positionSideModelMenu()
  }
  function toggleSideModelMenu(){
    if(sideModelMenuOpen.value)closeSideModelMenu(false)
    else openSideModelMenu()
  }
  function selectSideModel(model:string){
    if(!side.value)return
    side.value.model=model
    sideModelMenuOpen.value=false
    nextTick(()=>sideInput.value?.focus?.())
  }
  function sideModelKeyDown(e:KeyboardEvent){
    if(e.key==='Escape'){
      e.preventDefault()
      closeSideModelMenu(true)
      return
    }
    if(e.key==='Tab'){
      closeSideModelMenu(false)
      return
    }
    if(!['ArrowDown','ArrowUp','Home','End'].includes(e.key))return
    const opts=Array.from(sideModelMenu.value?.querySelectorAll<HTMLButtonElement>('.sideModelOption:enabled') || [])
    if(!opts.length)return
    e.preventDefault()
    const i=opts.indexOf(document.activeElement as HTMLButtonElement)
    const next=e.key==='Home' ? 0 : e.key==='End' ? opts.length-1 :
      e.key==='ArrowDown' ? (i<0 ? 0 : (i+1)%opts.length) : (i<=0 ? opts.length-1 : i-1)
    opts[next]?.focus?.()
    opts[next]?.scrollIntoView?.({block:'nearest'})
  }
  if(typeof window!=='undefined'){
    const onPointerDown=(e:PointerEvent)=>{
      if(!sideModelMenuOpen.value)return
      const target=e.target as Element | null
      if(target?.closest?.('.sideModelMenu, .sideModelTrigger'))return
      closeSideModelMenu(false)
    }
    const onResize=()=>{ if(sideModelMenuOpen.value)closeSideModelMenu(false) }
    window.addEventListener?.('pointerdown', onPointerDown, true)
    window.addEventListener?.('resize', onResize)
    if(getCurrentScope())onScopeDispose(()=>{
      window.removeEventListener?.('pointerdown', onPointerDown, true)
      window.removeEventListener?.('resize', onResize)
    })
  }
  watch(()=>state.saved.value.map(s=>s.ID),ids=>{
    for(const [id,item] of chats) if(!ids.includes(id)){
      item.forEach(t=>t.request?.abort())
      chats.delete(id)
    }
  })
  onScopeDispose(()=>chats.forEach(list=>list.forEach(t=>t.request?.abort())))
  function scrollSide(item:Side){
    nextTick(()=>{
      const el=sideHistory.value
      if(el && item===side.value) el.scrollTop=el.scrollHeight
    })
  }
  function sideSelection(){
    if(!canSide.value || side.value?.request)return
    const selection=window.getSelection?.()
    if(!selection?.rangeCount || selection.isCollapsed || !state.history.value?.contains(selection.getRangeAt(0).commonAncestorContainer))return
    const quote=selection.toString().trim(), id=state.current.value
    if(!quote)return
    const node=selection.getRangeAt(0).startContainer
    const row=(node instanceof Element?node:node.parentElement)?.closest<HTMLElement>('[data-message]')
    const index=Number(row?.dataset.message ?? -1)
    return ()=>{
      if(id!==state.current.value || !canSide.value || side.value?.request)return
      selection.removeAllRanges()
      toggleSide(quote,index)
    }
  }
  function showSideAsk(e:MouseEvent){
    const button=sideAsk.value
    if(!button || e.button!==0 || !sideSelection())return
    const rect=window.getSelection()!.getRangeAt(0).getBoundingClientRect()
    button.showPopover()
    const {offsetWidth:w,offsetHeight:h}=button
    button.style.left=Math.max(6,Math.min(e.clientX-w/2,innerWidth-w-6))+'px'
    button.style.top=Math.max(6,rect.top>h+8 ? rect.top-h-6 : Math.min(rect.bottom+6,innerHeight-h-6))+'px'
  }
  watch(state.current,()=>{
    sideAsk.value?.hidePopover?.()
    sideModelMenuOpen.value=false
  })
  watch(()=>!side.value?.open || !!side.value?.request, hidden=>{
    if(hidden)sideModelMenuOpen.value=false
  })
  function resumeSide(n:number){
    const list=threads.value
    if(!list?.[n] || (n!==0 && side.value?.request))return
    closeChild()
    sideModelMenuOpen.value=false
    if(n)list.unshift(...list.splice(n,1))
    const item=list[0]
    item.open=true
    scrollSide(item)
    nextTick(()=>sideInput.value?.focus())
  }
  function toggleSide(quote='',index=-1){
    if(!canSide.value)return
    sideModelMenuOpen.value=false
    const id=state.current.value
    if(!chats.has(id))chats.set(id,[])
    const list=chats.get(id)!
    if(!quote && list[0]?.open){
      list[0].open=false
      nextTick(()=>state.editor.value?.focus())
      return
    }
    if(list[0]?.request && quote)return
    const body=index<0?undefined:state.active.value?.Messages?.[index-offset()]?.Body
    let n=quote?list.findIndex(t=>t.index===index && t.body===body && t.origin===quote):0
    if(n<0 || !list.length){
      list.push({open:false,model:list[0]?.model||'',text:'',quote,origin:quote,index,body,turns:[],pending:'',error:''})
      n=list.length-1
    }else if(quote)list[n].quote=quote
    resumeSide(n)
  }
  async function sendSide(){
    const item=side.value, session=state.active.value
    const text=item?.text.trim()
    const prompt=text||(item?.quote?'请结合主对话解释这段内容。':'')
    if(!item || !session || !prompt || item.request)return
    sideModelMenuOpen.value=false
    const quote=item.quote, model=item.model, lead=model ? formatModelName(model, session.Lead) : session.Lead
    const Question=quote ? '> '+quote.replaceAll('\n','\n> ')+'\n\n'+prompt : prompt
    const request=new AbortController()
    item.request=request
    item.pending=prompt
    item.error=''
    scrollSide(item)
    try{
      const {Answer}=await api.apiRequest<{Answer:string}>('/api/chat/side','POST',{
        ID:session.ID,Project:session.Project,Model:model,Question,History:item.turns.slice(-12).map(({Question,Answer})=>({Question,Answer}))
      },request.signal)
      if(!Answer?.trim())throw Error('侧聊未返回内容')
      if(!request.signal.aborted){
        item.turns.push({Question,Answer,quote,prompt,lead})
        item.quote=item.text=''
      }
    }catch(err){
      if(!request.signal.aborted)item.error=String(err)
    }finally{
      item.pending=''
      item.request=undefined
      scrollSide(item)
      if(item===side.value && item.open && document.activeElement?.closest('.sideChat'))nextTick(()=>sideInput.value?.focus())
    }
  }
  function sideKey(e:KeyboardEvent){
    if(e.isComposing || e.shiftKey || e.key!=='Enter')return
    e.preventDefault()
    if(!e.repeat)void sendSide()
  }
  function bringSide(answer:string){
    const draft=state.draft.value
    if(!draft || !side.value)return
    draft.text+=(draft.text?'\n\n':'')+'[侧聊结论]\n'+answer
    const panel=sideHistory.value?.parentElement
    if(panel && getComputedStyle(panel).position==='absolute')side.value.open=false
    nextTick(()=>state.editor.value?.focus())
  }
  return {
    sideChat:side,sideModels,sideModelInvalid,sideDefaultModel,sideModelLabel,sideModelTitle,
    sideModelTrigger,sideModelMenu,sideModelMenuOpen,sideModelOpenBelow,sideModelMenuStyle,
    openSideModelMenu,toggleSideModelMenu,closeSideModelMenu,selectSideModel,sideModelKeyDown,
    sideSources,resumeSide,
    sideInput,sideHistory,sideAsk,sideSelection,showSideAsk,canSide,toggleSide,sendSide,sideKey,bringSide
  }
}
