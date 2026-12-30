import type {Upload} from './types'

import {createMarkdownStream} from './format'

export async function uploadAttachment(Name:string,body:Blob,signal?:AbortSignal):Promise<Upload>{
  if(body.size>512*1024*1024)throw Error(Name+' 超过 512 MiB')
  const res=await fetch('/api/chat/attachment?name='+encodeURIComponent(Name),{method:'POST',body,signal,credentials:'same-origin'})
  const result=await res.json()
  if(!res.ok||!result.ID||result.Size!==body.size)throw Error(result.error||'附件上传不完整，请重试')
  return result
}

function block(className:string,text=''){
  const el=document.createElement('div')
  el.className=className
  el.textContent=text
  return el
}

// 只使用工作台转义后的排版，不加载引用中的图片或打开项目文件。
function formattedText(text:string){
  const body=block('mdBody')
  body.innerHTML=createMarkdownStream({previewImages:false})(text,0).join('')
  body.querySelectorAll('.projectLink,a').forEach(link=>link.replaceWith(link.textContent||''))
  return body
}

export type ReferencePreview={title:string;earlier:boolean;rows:{role:string;text:string;images?:number;files:string[]}[]}
function snapshotView(preview:ReferencePreview,title:HTMLElement){
  const view=block('snapshotView')
  title.textContent=preview.title||'引用对话'
  if(preview.earlier)view.append(block('resourceMeta','仅预览最近一页，更早消息可在原对话查看'))
  for(const row of preview.rows){
    const user=row.role==='用户'
    const item=block(user?'snapshotMessage snapshotUser':'snapshotMessage')
    item.append(block('snapshotRole',row.role),user?block('snapshotPlain',row.text):formattedText(row.text))
    const files=row.files.slice()
    if(typeof row.images==='number'&&row.images>0)files.unshift(row.images+' 张图片')
    if(files.length)item.append(block('resourceMeta',files.join(' · ')))
    view.append(item)
  }
  return view
}

export function previewAttachment(file:Upload,reuse?:(file:Upload)=>void,source?:()=>void,frame?:(image:Blob)=>void,markdownClick?:(e:MouseEvent)=>void,preview?:ReferencePreview){
  const dialog=document.createElement('dialog')
  dialog.className='resourcePreview'
  const controller=new AbortController()
  const bar=document.createElement('header')
  const info=block('resourceInfo')
  const name=block('resourceTitle',file.Source?'引用对话':file.Name)
  name.title=file.Name
  const kind=file.Source?'对话引用':/\.([a-z0-9]{1,10})$/i.exec(file.Name)?.[1].toUpperCase()||'文件'
  const size=file.Source?undefined:file.Size
  const units=size==null?'':size<1024?size+' B':size<1048576?(size/1024).toFixed(1)+' KiB':(size/1048576).toFixed(1)+' MiB'
  info.append(name,block('resourceMeta',[kind,units].filter(Boolean).join(' · ')))
  const tools=block('resourceActions')
  bar.append(info,tools)
  const action=(label:string,run:()=>void)=>{
    const b=document.createElement('button')
    b.type='button';b.textContent=label;b.className='textBtn'
    b.onclick=()=>{dialog.close();run()}
    tools.append(b)
  }
  if(source)action('原对话',source)
  if(reuse)action('重新添加',()=>reuse(file))
  const url='/api/chat/attachment?id='+encodeURIComponent(file.ID||'')
  if(file.ID&&!file.Source){
    const link=document.createElement('a')
    link.href=url+'&download='+encodeURIComponent(file.Name)
    link.download=file.Name;link.textContent='下载';link.className='textBtn'
    tools.append(link)
  }
  action('关闭',()=>{})
  const content=block('resourceContent')
  content.tabIndex=0
  if(markdownClick)content.onclick=e=>{
    if((e.target as Element).closest('.codeCopyBtn,.codeToggleBtn,.tableCopyBtn'))markdownClick(e)
  }
  dialog.setAttribute('aria-label',file.Source?'对话引用':file.Name)
  dialog.append(bar,content)
  const video=/\.(mp4|mov|webm|m4v|ogv)$/i.test(file.Name)
  const media=video||/\.(mp3|wav|ogg|m4a|flac)$/i.test(file.Name)
  const pre=document.createElement('pre')
  pre.className='resourceRaw'
  content.append(pre)
  function display(text:string,truncated=false){
    pre.textContent=text||'文件内容为空'
    if(preview||text&&/\.(md|markdown)$/i.test(file.Name)){
      const view=preview?snapshotView(preview,name):formattedText(text)
      pre.hidden=true
      content.append(view)
      const toggle=document.createElement('button')
      toggle.className='textBtn resourceToggle'
      toggle.textContent='原文'
      let offset=0
      toggle.onclick=()=>{
        const previous=content.scrollTop
        view.hidden=pre.hidden
        pre.hidden=!view.hidden
        toggle.textContent=pre.hidden?'原文':'预览'
        content.scrollTop=offset
        offset=previous
      }
      tools.prepend(toggle)
    }
    if(truncated)content.append(block('resourceMeta','仅预览前 256 KiB'))
  }
  if(preview){
    display(preview.rows.map(r=>r.role+'：'+r.text).join('\n\n'))
  }else if(file.Source){
    pre.textContent='请从引用对话入口预览'
  }else if(file.ID&&/\.(png|jpe?g|gif|bmp|webp|avif|ico)$/i.test(file.Name)){
    const image=document.createElement('img')
    image.alt=file.Name
    image.onerror=()=>{image.remove();pre.textContent='无法显示图片，请下载后查看'}
    image.src=url
    content.append(image)
  }else if(media&&file.ID){
    const el=document.createElement(video?'video':'audio')
    el.controls=true;el.preload='metadata';el.src=url
    el.onerror=()=>pre.textContent='当前系统无法播放此媒体，或附件已失效'
    content.append(el)
    if(video&&frame){
      const capture=document.createElement('button')
      capture.className='textBtn';capture.textContent='添加当前帧';capture.disabled=true
      el.onloadeddata=()=>capture.disabled=false
      capture.onclick=()=>{
        const player=el as HTMLVideoElement
        player.pause()
        const canvas=document.createElement('canvas')
        const scale=Math.min(1,2048/Math.max(player.videoWidth,player.videoHeight))
        canvas.width=Math.round(player.videoWidth*scale);canvas.height=Math.round(player.videoHeight*scale)
        canvas.getContext('2d')?.drawImage(player,0,0,canvas.width,canvas.height)
        canvas.toBlob(blob=>{if(blob&&dialog.open){dialog.close();frame(blob)}},'image/png')
      }
      tools.insertBefore(capture,tools.lastElementChild)
    }
  }else if(file.ID){
    pre.textContent='正在读取…'
    void fetch(url,{headers:{Range:'bytes=0-262143'},signal:controller.signal}).then(async r=>{
      if(!r.ok&&file.Size!==0)throw Error('附件不可用，请重新添加')
      const bytes=new Uint8Array(await r.arrayBuffer())
      const utf16=bytes[0]===255&&bytes[1]===254?'utf-16le':bytes[0]===254&&bytes[1]===255?'utf-16be':''
      if(!utf16&&bytes.includes(0))throw Error('二进制附件，可下载后查看')
      const decode=(encoding:string)=>new TextDecoder(encoding,{fatal:true}).decode(bytes,{stream:(file.Size||0)>bytes.length})
      let text:string
      try{text=decode(utf16||'utf-8')}catch{
        try{if(utf16)throw Error();text=decode('gbk')}catch{throw Error('无法识别文本编码，请转为 UTF-8 或下载后查看')}
      }
      if(dialog.open)display(text,(file.Size||0)>bytes.length)
    }).catch(e=>{if(dialog.open)pre.textContent=e.message})
  }else display(file.Text||'')
  dialog.onclose=()=>{
    controller.abort()
    dialog.querySelector('img')?.removeAttribute('src')
    const player=dialog.querySelector('video,audio') as HTMLMediaElement|null
    if(player){player.pause();player.removeAttribute('src');player.load()}
    dialog.remove()
  }
  document.body.append(dialog)
  dialog.showModal()
}
