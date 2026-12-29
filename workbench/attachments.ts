import type {Upload} from './types'

export async function uploadAttachment(Name:string,body:Blob,signal?:AbortSignal):Promise<Upload>{
  if(body.size>512*1024*1024)throw Error(Name+' 超过 512 MiB')
  const res=await fetch('/api/chat/attachment?name='+encodeURIComponent(Name),{method:'POST',body,signal,credentials:'same-origin'})
  const result=await res.json()
  if(!res.ok||!result.ID||result.Size!==body.size)throw Error(result.error||'附件上传不完整，请重试')
  return result
}

// 原生模态框托管焦点与 Esc，不把文件内容交给 HTML 解析器。
export function previewAttachment(file:Upload,reuse?:(file:Upload)=>void,source?:()=>void,frame?:(image:Blob)=>void){
  const dialog=document.createElement('dialog')
  dialog.className='resourcePreview'
  const controller=new AbortController()
  const bar=document.createElement('header')
  const name=document.createElement('strong')
  name.textContent=file.Name
  bar.append(name)
  const action=(label:string,run:()=>void)=>{
    const b=document.createElement('button')
    b.type='button';b.textContent=label;b.className='textBtn'
    b.onclick=()=>{dialog.close();run()}
    bar.append(b)
  }
  if(source)action('原对话',source)
  if(reuse)action('重新添加',()=>reuse(file))
  const url='/api/chat/attachment?id='+encodeURIComponent(file.ID||'')
  if(file.ID){
    const link=document.createElement('a')
    link.href=url+'&download='+encodeURIComponent(file.Name)
    link.download=file.Name;link.textContent='下载';link.className='textBtn'
    bar.append(link)
  }
  action('关闭',()=>{})
  dialog.append(bar)
  const video=/\.(mp4|mov|webm|m4v|ogv)$/i.test(file.Name)
  const media=video||/\.(mp3|wav|ogg|m4a|flac)$/i.test(file.Name)
  const pre=document.createElement('pre')
  dialog.append(pre)
  if(media&&file.ID){
    const el=document.createElement(video?'video':'audio')
    el.controls=true;el.preload='metadata';el.src=url
    el.onerror=()=>pre.textContent='当前系统无法播放此媒体，或附件已失效'
    dialog.append(el)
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
      bar.insertBefore(capture,bar.lastElementChild)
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
      if(file.Source)text=text.split('\n').map(line=>{
        try{const row=JSON.parse(line);return (row.role||'')+'　'+(row.text||row.title||'')}catch{return line}
      }).join('\n\n')
      pre.textContent=text+((file.Size||0)>bytes.length?'\n…仅预览前 256 KiB':'')
    }).catch(e=>pre.textContent=e.message)
  }else pre.textContent=file.Text||''
  dialog.onclose=()=>{
    controller.abort()
    const player=dialog.querySelector('video,audio') as HTMLMediaElement|null
    if(player){player.pause();player.removeAttribute('src');player.load()}
    dialog.remove()
  }
  document.body.append(dialog)
  dialog.showModal()
}
