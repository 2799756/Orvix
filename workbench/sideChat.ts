import {computed, nextTick, onScopeDispose, reactive, ref, watch} from 'vue'
import type {PanelState} from './panel'
import type {createApi} from './api'

type Turn = {Question:string; Answer:string; quote:string; prompt:string; lead:string}
type Side = {open:boolean; text:string; quote:string; turns:Turn[]; pending:string; error:string; request?:AbortController}

export function createSideChat(state:PanelState, api:ReturnType<typeof createApi>, closeChild:()=>void){
  const chats=reactive(new Map<number,Side>())
  const sideInput=ref<HTMLTextAreaElement>()
  const sideHistory=ref<HTMLElement>()
  const sideAsk=ref<HTMLButtonElement>()
  const canSide=computed(()=>!state.paneID && !state.active.value?.Detached &&
    state.saved.value.some(s=>s.ID===state.current.value && !s.ParentID && s.Status!=='已归档'))
  const side=computed(()=>canSide.value ? chats.get(state.current.value) : undefined)
  watch(()=>state.saved.value.map(s=>s.ID),ids=>{
    for(const [id,item] of chats) if(!ids.includes(id)){
      item.request?.abort()
      chats.delete(id)
    }
  })
  onScopeDispose(()=>chats.forEach(item=>item.request?.abort()))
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
    return ()=>{
      if(id!==state.current.value || !canSide.value || side.value?.request)return
      selection.removeAllRanges()
      closeChild()
      toggleSide(quote)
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
  watch(state.current,()=>sideAsk.value?.hidePopover())
  function toggleSide(quote=''){
    if(!canSide.value)return
    const id=state.current.value
    if(!chats.has(id)) chats.set(id,{open:false,text:'',quote:'',turns:[],pending:'',error:''})
    const item=chats.get(id)!
    item.open=!!quote || !item.open
    if(quote)item.quote=quote
    if(item.open)scrollSide(item)
    nextTick(()=> (item.open?sideInput:state.editor).value?.focus())
  }
  async function sendSide(){
    const item=side.value, session=state.active.value
    const text=item?.text.trim()
    const prompt=text||(item?.quote?'请结合主对话解释这段内容。':'')
    if(!item || !session || !prompt || item.request)return
    const quote=item.quote, lead=session.Lead
    const Question=quote ? '> '+quote.replaceAll('\n','\n> ')+'\n\n'+prompt : prompt
    const request=new AbortController()
    item.request=request
    item.pending=prompt
    item.error=''
    scrollSide(item)
    try{
      const {Answer}=await api.apiRequest<{Answer:string}>('/api/chat/side','POST',{
        ID:session.ID,Project:session.Project,Question,History:item.turns.slice(-12).map(({Question,Answer})=>({Question,Answer}))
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
  return {sideChat:side,sideInput,sideHistory,sideAsk,sideSelection,showSideAsk,canSide,toggleSide,sendSide,sideKey,bringSide}
}
