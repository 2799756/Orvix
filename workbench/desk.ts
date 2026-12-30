import {computed,nextTick,onScopeDispose,reactive,ref,watch} from 'vue'
import type {PanelState} from './panel'
import type {createApi} from './api'
import type {createChat} from './chat'
import type {createServices} from './services'
import type {Draft,Session,Message,Upload,ContextMenuItem} from './types'
import type {ReferencePreview} from './attachments'
import {needsUpload,savePastes} from './pasteDraft'
import {standaloneChat,maxAttachments,quoteID} from './types'
import {createMarkup} from './markup'

type Stash={ID:string;At:number;Text:string;Count:number;Files:Draft['files'];Images:string[]}
type StashStore={lists:Map<string,Stash[]>;versions:Map<string,number>;loaded:Set<string>;inflight:Map<string,Promise<void>>}
const stashStores=new WeakMap<object,StashStore>()
function getStashStore(owner:object):StashStore{
  let store=stashStores.get(owner)
  if(!store){
    store={lists:reactive(new Map()),versions:new Map(),loaded:new Set(),inflight:new Map()}
    stashStores.set(owner,store)
  }
  return store
}
type Page={Key:string;Messages:Message[];Start:number;Total:number}
export function createDesk(state:PanelState,api:ReturnType<typeof createApi>,chat:ReturnType<typeof createChat>,services:ReturnType<typeof createServices>){
 const {active,current,draft,saved,editor}=state
 const {workspaceView}=services
 const {showToast,apiRequest}=api
 const markup=createMarkup(state,api,chat)
 const mode=ref<''|'stash'|'quote'>(''),query=ref('')
 const source=state.channel.quoteSource
 const projectName=(s:Session)=>state.projects.value.find(p=>p.ID===s.Project)?.Name||'独立对话'
 const find=(id:number)=>state.sessions.value.find(s=>s.ID===id&&!s.Detached)
 function jump(s:Session){
   const parent=s.ParentID?find(s.ParentID):s
   if(!parent)return showToast('找不到所属会话')
   chat.select(parent)
   if(s.ParentID){chat.openSubtask(s.ID);chat.markSessionViewed(s)}
 }
 const panes=ref<number[]>([]),width=ref(42)
 const focused=ref(0),primary=ref(0),selectedSide=ref(0)
 const inGroup=computed(()=>primary.value===current.value&&panes.value.length>0)
 const selected=computed(()=>split.value&&panes.value.includes(selectedSide.value)?selectedSide.value:current.value)
 function selectRow(s:Session){
   const side=panes.value.includes(s.ID)
   const main=side?find(primary.value):s
   if(!main)return chat.select(s)
   if(!split.value||main.ID!==current.value)chat.select(main)
   if(side){focused.value=s.ID;chat.markSessionViewed(s)}
   selectedSide.value=side?s.ID:0
   if(!split.value)return
   void nextTick(()=>{
     if(selected.value!==s.ID)return
     const target=side?'.deskSides>section[data-session="'+s.ID+'"]':'.workspaceStage>.chatMain'
     document.querySelector<HTMLElement>(target+' .composerInput')?.focus({preventScroll:true})
   })
 }
 const expandedPane=computed(()=>panes.value.includes(focused.value)?focused.value:panes.value[0])
 // 窄窗先展开收起的副屏，再点已展开标题进入该会话。
 function selectPane(e:MouseEvent,s:Session){
   const section=(e.currentTarget as HTMLElement).closest('section')
   if(!section?.querySelector<HTMLElement>('.deskBody')?.offsetHeight){focused.value=s.ID;return}
   jump(s)
 }
 const sides=computed(()=>panes.value.map(find).filter((s):s is Session=>!!s&&s.ID!==current.value))
 const split=computed(()=>inGroup.value&&workspaceView.value==='chat'&&!!active.value&&!!sides.value.length&&!services.expanded.value)
 function remove(id:number){panes.value=panes.value.filter(n=>n!==id)}
 function pin(s:Session){
   if(!s||s.Detached||s.ParentID||s.ID===current.value||!active.value)return
   if(!inGroup.value){primary.value=current.value;panes.value=[]}
   if(panes.value.includes(s.ID))return remove(s.ID)
   if(panes.value.length>=3){showToast('最多同时查看四个对话');return}
   workspaceView.value='chat';services.expanded.value=false
   chat.ensureDraft(s);panes.value.push(s.ID);focused.value=s.ID;mode.value=''
 }
 // 仅显式打开副屏时交换位置，组外对话不参与交换。
 watch(current,id=>{
   mode.value='';markup.close()
   selectedSide.value=0
   if(!panes.value.includes(id))return
   if(focused.value===id)focused.value=primary.value
   panes.value=panes.value.map(n=>n===id?primary.value:n).filter(n=>!!find(n))
   primary.value=id
 },{flush:'sync'})
 watch(saved,()=>{
   if(!find(primary.value))panes.value=[]
   else if(panes.value.some(n=>!find(n)))panes.value=panes.value.filter(n=>!!find(n))
 })
 const childWidth=ref(42), childOverlayWidth=ref(100)
 function resize(e:PointerEvent,child=false){
   const handle=e.currentTarget as HTMLElement
   const sides=handle.parentElement!,stage=sides.parentElement!
   if(e.button!==0||!e.isPrimary||handle.onpointermove||!stage.clientWidth)return
   // 按实际显示宽度和鼠标位移计算，避免按下时跳到限宽位置。
   const initial=sides.getBoundingClientRect().width,total=stage.clientWidth
   const overlay=child && getComputedStyle(sides).position==='absolute'
   const targetWidth=child ? (overlay ? childOverlayWidth : childWidth) : width
   handle.setPointerCapture(e.pointerId)
   handle.onpointermove=ev=>{
     if(ev.pointerId===e.pointerId)targetWidth.value=Math.min(overlay?100:65,Math.max(25,(initial+e.clientX-ev.clientX)*100/total))
   }
   handle.onlostpointercapture=ev=>{
     if(ev.pointerId===e.pointerId)handle.onpointermove=handle.onlostpointercapture=null
   }
 }
 const candidates=computed(()=>saved.value.filter(s=>!s.Detached&&!s.ParentID&&s.ID!==current.value&&
   (s.Title+' '+projectName(s)+' '+s.ID).toLowerCase().includes(query.value.trim().toLowerCase())))
 const subscribed=computed(()=>[...new Set([...(split.value?sides.value.filter(s=>saved.value.includes(s)).map(s=>s.ID):[]),...(source.value?[source.value]:[])])])
 if(!state.paneID)watch(()=>subscribed.value.join(','),()=>{void state.command('observe',0,undefined,undefined,undefined,{IDs:subscribed.value})})
 function open(kind:'quote'){query.value='';mode.value=kind}
 function quoteTitle(file:Draft['files'][number]){
   const id=quoteID(file)
   return id ? find(id)?.Title||'对话 #'+id : ''
 }
 // 历史消息只保留用顿号分隔的附件名，按完整文件名还原引用标题。
 function sentFileNames(names:string){
   return names.replace(/(^|、)会话-(\d+)(?=、|$)/g,(name,separator,id)=>{
     const session=find(Number(id))
     return session ? separator+'@'+(session.Title||'对话 #'+id) : name
   })
 }
 function isSentQuote(name:string){
   return !name.includes('、') && sentFileNames(name)!==name
 }
 function viewQuote(file:Draft['files'][number]){
   const s=find(quoteID(file))
   if(s)jump(s)
   else showToast('找不到原对话')
 }
 const reading=ref(false)
 let controller:AbortController|undefined
 onScopeDispose(()=>controller?.abort())
 watch(current,()=>controller?.abort())
 // 未订阅的实时会话只有列表信息，等到正文可用后记录消息边界。
 function waitForSession(id:number,signal:AbortSignal){
   return new Promise<Session>((resolve,reject)=>{
     const stop=watch(()=>find(id),s=>{
       if(!s||s.HistoryKey||s.Messages){
         cleanup()
         if(s)resolve(s)
         else reject(Error('找不到原对话'))
       }
     })
     const timer=setTimeout(()=>{cleanup();reject(Error('读取对话超时，请重试'))},10000)
     function cleanup(){stop();clearTimeout(timer);signal.removeEventListener('abort',cancel)}
     function cancel(){cleanup();reject(signal.reason)}
     signal.addEventListener('abort',cancel)
     source.value=id
   })
 }
 // 预览在本地按需加载，发送请求不携带历史正文。
 function snapshotText(value:string){
   return value.replace(/((?:\b[\w.-]*(?:password|passwd|secret|token|api[_-]?key|authorization)|密码|密钥)["']?\s*[:=：]\s*)(?:"[^"\r\n]*"|'[^'\r\n]*'|(?:bearer\s+|basic\s+)?[^\s,;，；}]+)/gi,'$1[已遮盖]')
     .replace(/\bBearer\s+[a-z0-9._~+\/=-]+/gi,'Bearer [已遮盖]')
 }
 async function previewQuote(file:Upload,history=false){
   const original=find(file.Source||0)
   if(!original||original.Detached||!file.Until)return showToast('引用对话不可用')
   if(reading.value||source.value&&!original.HistoryKey&&!original.Messages)return showToast('正在读取其他对话')
   const owner=draft.value
   controller=new AbortController()
   const {signal}=controller
   reading.value=true
   try{
     const s=original.HistoryKey||original.Messages?original:await waitForSession(original.ID,signal)
     const key=s.HistoryKey
     const before=file.Until
     let rows=(s.Messages||[]).slice(0,before)
     if(key){
       const page=await apiRequest<Page>('/api/chat/history?id='+s.ID+'&key='+encodeURIComponent(key)+'&before='+before,'GET',undefined,signal)
       if(page.Key!==key||page.Start>=before||find(s.ID)?.HistoryKey!==key)throw Error('对话已更新，请重新引用')
       rows=page.Messages
     }
     if(!rows.length||file.LastAt&&rows.at(-1)?.At!==file.LastAt||file.Version&&file.Version!==key)throw Error('对话已更新，请重新引用')
     const preview:ReferencePreview={title:snapshotText(s.Title||''),earlier:before>rows.length,rows:rows
       .filter(m=>!m.Maintenance&&(m.Body?.trim()||m.ImageIDs?.length||m.UploadedFiles?.length||m.AttachedFiles?.length)&&m.Label!=='权限审批'&&m.Label!=='交互提问')
       .map(m=>({role:m.User?'用户':snapshotText(m.Label||s.Lead),text:snapshotText(m.Body||''),images:m.ImageIDs?.length,files:[...(m.UploadedFiles||[]).map(f=>f.Name),...m.AttachedFiles||[]].map(snapshotText)}))}
     if(!signal.aborted&&owner===draft.value)chat.viewResource(file,history,()=>viewQuote(file),preview)
   }catch(e){if(!signal.aborted)showToast(e instanceof Error?e.message:String(e))}
   finally{
     if(source.value===original.ID)source.value=0
     reading.value=false
     controller=undefined
   }
 }
 const sessionType='application/x-orvix-session'
 const dragging=ref(0),quoteTarget=ref(0)
 const dragTitle=computed(()=>find(dragging.value)?.Title||'对话')
 const fromPane=ref(false),moving=ref(0),before=ref(0),after=ref(0)
 // 副屏只重排视图，侧栏只允许同项目、同置顶分组内排序。
 function canSort(s:Session,pane:boolean){
   const src=find(moving.value)
   if(!src||fromPane.value!==pane||s.ID===src.ID)return false
   if(pane)return panes.value.includes(src.ID)&&panes.value.includes(s.ID)
   return s.ID>0&&!s.Detached&&s.Project===src.Project&&!!s.Pinned===!!src.Pinned&&s.Status!=='已归档'&&src.Status!=='已归档'
 }
 function sortOver(e:DragEvent,s:Session,pane:boolean){
   if(pane!==fromPane.value)return
   dragging.value=quoteTarget.value=0
   if(!canSort(s,pane)||!e.dataTransfer){before.value=after.value=0;return}
   e.preventDefault()
   e.dataTransfer.dropEffect='move'
   const rect=(e.currentTarget as HTMLElement).getBoundingClientRect()
   const above=e.clientY<rect.top+rect.height/2
   before.value=above?s.ID:0
   after.value=above?0:s.ID
 }
 function sortDrop(e:DragEvent,s:Session,pane:boolean){
   if(!canSort(s,pane)||Number(e.dataTransfer?.getData(sessionType))!==moving.value)return
   e.preventDefault()
   const id=moving.value,below=after.value===s.ID
   if(pane){
     const ids=panes.value.filter(n=>n!==id)
     ids.splice(ids.indexOf(s.ID)+Number(below),0,id)
     panes.value=ids;focused.value=id
   }else chat.moveSession(find(id)!,s,below)
   endDrag()
 }
 const dragHint=computed(()=>!inGroup.value?'':panes.value.includes(dragging.value)?'该对话已在分屏中':
   panes.value.length>=3?'最多同时查看四个对话':'')
 // 只接受侧栏发起的对话拖动，保留输入框原有的引用行为。
 function startDrag(e:DragEvent,s:Session,pane=false){
   if(!e.dataTransfer)return
   e.dataTransfer.setData(sessionType,String(s.ID))
   moving.value=s.ID;fromPane.value=pane
 }
 function endDrag(){moving.value=dragging.value=quoteTarget.value=before.value=after.value=0;fromPane.value=false}
 function dragComposer(e:DragEvent,id:number){
   if(!e.dataTransfer?.types.includes(sessionType))return
   e.stopPropagation()
   e.preventDefault()
   dragging.value=before.value=after.value=0
   quoteTarget.value=!fromPane.value&&moving.value&&moving.value!==id?id:0
   e.dataTransfer.dropEffect=quoteTarget.value?'copy':'none'
 }
 function dragOver(e:DragEvent){
   quoteTarget.value=0
   if(fromPane.value||!moving.value||moving.value===current.value||!e.dataTransfer?.types.includes(sessionType)||workspaceView.value!=='chat'||!active.value)return
   before.value=after.value=0
   dragging.value=moving.value
   e.preventDefault()
   e.dataTransfer.dropEffect='copy'
 }
 function dropSplit(e:DragEvent){
   const id=dragging.value
   if(!id||Number(e.dataTransfer?.getData(sessionType))!==id)return
   e.preventDefault()
   endDrag()
   const s=find(id)
   if(s&&workspaceView.value==='chat'&&(!inGroup.value||!panes.value.includes(id)))pin(s)
 }
 function dropComposer(e:DragEvent,id:number,attach:(s:Session)=>void){
   if(!e.dataTransfer?.types.includes(sessionType))return
   e.stopPropagation()
   e.preventDefault()
   const s=find(moving.value)
   const valid=!fromPane.value&&s&&id!==s.ID&&String(s.ID)===e.dataTransfer.getData(sessionType)
   endDrag()
   if(valid)attach(s)
 }
 function pasteQuote(e:ClipboardEvent){
   const data=e.clipboardData
   if(!data||data.files?.length)return false
   const text=data.getData('text/plain').trim()
   if(!/^[1-9]\d*$/.test(text))return false
   const s=find(Number(text))
   if(!s||String(s.ID)!==text||s.ID===current.value||s.ParentID||!saved.value.includes(s))return false
   e.preventDefault()
   void quote(s)
   return true
 }
 async function quote(s:Session){
   const d=draft.value
   if(d?.loading)return showToast('正在加载附件，请稍后再试')
   if(!d||s.ID===current.value||s.Detached||s.ParentID||!saved.value.includes(s))return
   if(reading.value||source.value&&!s.HistoryKey&&!s.Messages)return showToast('正在读取其他对话')
   mode.value=''
   if(d.files.some(f=>quoteID(f)===s.ID))return showToast('已引用该对话')
   if(d.files.length+d.images.length>=maxAttachments)return showToast('附件数量已达上限')
   d.loading=reading.value=true
   controller=new AbortController()
   const {signal}=controller
   try{
     const session=s.HistoryKey||s.Messages?s:await waitForSession(s.ID,signal)
     signal.throwIfAborted()
     const Until=session.HistoryKey?session.HistoryCount:session.Messages?.length
     if(!Until)throw Error('这段对话暂无可引用的消息')
     const file={Name:'会话-'+s.ID,ID:'thread:'+s.ID,Until,Version:session.HistoryKey,LastAt:session.HistoryKey?undefined:session.Messages?.at(-1)?.At}
     if(signal.aborted||draft.value!==d)return
     d.files.push({...file,Source:s.ID})
   }catch(e){if(!signal.aborted&&draft.value===d)showToast(e instanceof Error?e.message:String(e))}
   finally{
     if(!s.HistoryKey&&!s.Messages&&source.value===s.ID)source.value=0
     controller=undefined
     d.loading=reading.value=false
     if(draft.value===d){await nextTick();editor.value?.focus()}
   }
 }
 function actions(s:Session):ContextMenuItem[]{
   if(s.Detached||s.ParentID||!saved.value.includes(s))return []
   const items:ContextMenuItem[]=[{label:'复制 ID', icon: 'copy',run:()=>api.copyPlainText(String(s.ID),'已复制对话 ID')}]
   if(active.value&&s.ID!==current.value)items.push(
     {label:inGroup.value&&panes.value.includes(s.ID)?'移出分屏':'加入分屏', icon: 'split',run:()=>pin(s)},
     {label:'引用到当前对话', icon: 'link',run:()=>void quote(s)})
   return [...items,{divider:true}]
 }
 const stashStore=getStashStore(services)
 const stashProject=computed(()=>{
   const s=active.value
   if(!s||s.Detached||!s.Project)return ''
   return s.Project===standaloneChat||state.projects.value.some(p=>p.ID===s.Project)?s.Project:''
 })
 const entries=computed<Stash[]>(()=>stashProject.value?stashStore.lists.get(stashProject.value)||[]:[])
 watch(()=>entries.value.length,count=>{
   if(!count&&mode.value==='stash'){
     mode.value=''
     if(!markup.src)nextTick(()=>editor.value?.focus())
   }
 })
 const saving=ref(false),error=ref('')
 function setStashRows(project:string,rows:Stash[]){
   stashStore.versions.set(project,(stashStore.versions.get(project)||0)+1)
   stashStore.lists.set(project,Array.isArray(rows)?rows:[])
   stashStore.loaded.add(project)
 }
 function loadStash(project:string){
   if(!project||stashStore.loaded.has(project)||stashStore.inflight.has(project))return
   const version=stashStore.versions.get(project)||0
   const task=apiRequest<Stash[]>('/api/prompts?project='+encodeURIComponent(project))
     .then(rows=>{
       if((stashStore.versions.get(project)||0)!==version)return
       stashStore.lists.set(project,Array.isArray(rows)?rows:[])
       stashStore.loaded.add(project)
     })
     .catch(()=>{})
     .finally(()=>{stashStore.inflight.delete(project)})
   stashStore.inflight.set(project,task)
 }
 watch(stashProject,project=>{if(project)loadStash(project)},{immediate:true})
 // 恢复为副本，保留原条目直到用户明确移除；输入非空时绝不覆盖。
 async function stash(op:'save'|'list'|'read'|'delete'='save',id=''){
   const d=draft.value,s=active.value
   if(!d||!s||d.loading||saving.value||s.Detached||!s.Project)return
   const project=s.Project
   const filled=()=>!!(d.text||d.images.length||d.files.length)
   if(op==='save'&&!filled())op='list'
   if(op==='read'&&filled()){error.value='请先暂存或清空当前输入';return}
   const url='/api/prompts?project='+encodeURIComponent(project)+(id?'&id='+encodeURIComponent(id):'')
   saving.value=true;error.value=''
   try{
     if(op==='read'){
       const row=await apiRequest<Stash>(url)
       if(d!==draft.value||filled()||d.loading||mode.value!=='stash')return
       d.text=row.Text;d.images=row.Images||[];d.files=row.Files||[]
       mode.value='';await nextTick();editor.value?.focus()
     }else{
       if(op==='save'&&needsUpload(d)){
         await savePastes(d)
         if(d!==draft.value||needsUpload(d))return
       }
       const snap={Text:d.text,Images:[...d.images],Files:[...d.files]}
       const rows=await apiRequest<Stash[]>(url,op==='list'?'GET':'POST',op==='save'?snap:undefined)
       setStashRows(project,rows)
       if(d!==draft.value)return
       if(op==='save'){
         if(!d.loading&&d.text===snap.Text&&d.images.length===snap.Images.length&&d.images.every((v,i)=>v===snap.Images[i])&&d.files.length===snap.Files.length&&d.files.every((v,i)=>v===snap.Files[i])){
           d.text='';d.images=[];d.files=[]
         }
         showToast('已暂存 · 空输入框按 Ctrl+S 恢复')
       }else if(op==='list')mode.value='stash'
     }
   }catch(e){error.value=String(e);showToast(error.value)}
   finally{saving.value=false}
 }
 return reactive({selectRow,selected,selectedSide,markup,mode,query,projectName,split,sides,panes,width,childWidth,childOverlayWidth,resize,remove,pin,
 dragging,dragHint,dragTitle,sortOver,sortDrop,fromPane,before,after,expandedPane,selectPane,startDrag,endDrag,dragOver,dropSplit,
 candidates,reading,quoteTitle,sentFileNames,isSentQuote,viewQuote,previewQuote,open,quoteTarget,dragComposer,dropComposer,pasteQuote,quote,actions,entries,saving,error,stash})
}
