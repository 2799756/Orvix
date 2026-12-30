import {computed,nextTick,shallowRef,watch,type Ref} from 'vue'
import type {Draft,Upload} from './types'
import {uploadAttachment} from './attachments'

const name='粘贴文本.txt'
// 正文仅属于草稿。避免将大段文本序列化到工作台命令、历史或暂存列表。
const content=Symbol('paste')
type PasteFile=Upload & {[content]?:string}
export function pastedFile(text:string):PasteFile{
  return {Name:name,[content]:text}
}
function isPaste(file:string|PasteFile):file is PasteFile{
  return typeof file!=='string' && file.Name===name && (file[content]!==undefined || !!file.ID)
}
export function needsUpload(d:Draft){
  return d.files.some(f=>isPaste(f)&&!f.ID)
}

// 发送、排队和暂存共用上传逻辑。失败保留正文，已成功的附件重试时不重复上传。
export async function savePastes(d:Draft){
  d.loading=true
  d.uploadStatus='正在保存粘贴文本…'
  try{
    for(const f of [...d.files]){
      if(!isPaste(f)||f.ID)continue
      const text=f[content]
      if(!text)throw Error('粘贴文本为空，请输入内容或移除附件')
      const upload=await uploadAttachment(name,new Blob([text],{type:'text/plain'}))
      if(!d.files.includes(f)||text!==f[content])throw Error('附件已更改，请重试')
      Object.assign(f,upload)
    }
  }finally{
    d.loading=false
    d.uploadStatus=undefined
  }
}

export function createPasteEditor(draft:Ref<Draft>,showToast:(message:string)=>void){
  const selected=shallowRef<PasteFile>()
  const editingPaste=computed(()=>selected.value&&draft.value?.files.includes(selected.value)?selected.value:undefined)
  const pasteText=computed({
    get:()=>editingPaste.value?.[content]??'',
    set:(text:string)=>{
      const file=editingPaste.value
      if(!file||draft.value.loading)return
      // 复制后再编辑，不能改变历史消息、排队消息或上次提交的附件。
      if(file.ID){
        const files=draft.value.files,i=files.indexOf(file)
        files[i]=pastedFile(text)
        selected.value=files[i] as PasteFile
      }else file[content]=text
    },
  })
  let trigger:HTMLButtonElement|undefined
  watch(editingPaste,file=>{
    if(!file){
      selected.value=undefined
      trigger=undefined
    }
  })
  function closePaste(){
    selected.value=undefined
    trigger?.focus()
  }
  async function togglePaste(file:PasteFile,button:HTMLButtonElement){
    if(file===editingPaste.value)return closePaste()
    const d=draft.value
    if(d.loading)return
    // 暂存或排队恢复时仅有附件编号，首次展开才读取完整正文。
    if(file[content]===undefined && file.ID){
      d.loading=true
      try{
        const res=await fetch('/api/chat/attachment?id='+encodeURIComponent(file.ID))
        if(!res.ok)throw Error()
        file[content]=await res.text()
      }catch{
        showToast('无法读取粘贴文本，请重试')
        return
      }finally{d.loading=false}
    }
    if(d!==draft.value||!d.files.includes(file))return
    trigger=button
    selected.value=file
    await nextTick()
    button.closest('.composerCard')?.querySelector<HTMLTextAreaElement>('.pasteEditor')?.focus()
  }
  return {editingPaste,pasteText,isPaste,togglePaste,closePaste}
}
