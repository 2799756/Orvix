import { computed, nextTick, reactive, ref, watch } from 'vue'
import { createImageZoom } from './imageZoom'
import type { PanelState } from './panel'
import type { createServices } from './services'

export function createChatPreview(
  state:PanelState,
  services:Pick<ReturnType<typeof createServices>,'showContextMenu'|'ctxMenu'>,
  showToast:(message:string)=>void,
  closePopovers:()=>void,
  attach:(file:Blob)=>Promise<boolean>,
){
  const {draft,active,notice}=state
  const {previewImages,previewIndex,previewAttach}=state.channel
  const previewImg=ref<HTMLImageElement>(),previewAdding=ref(false)
  const previewZoom=reactive(createImageZoom(()=>previewImg.value||null))
  const previewFailed=ref(false)
  watch([previewImages,previewIndex],()=>{
    if(previewFailed.value && document.activeElement?.matches('.previewRetry'))focusActions()
    previewFailed.value=false
    previewZoom.reset()
  })
  function failPreview(event:Event){
    if(event.target!==previewImg.value)return
    previewFailed.value=true
    nextTick(()=>document.querySelector<HTMLButtonElement>('.previewRetry')?.focus())
  }
  function focusActions(){
    nextTick(()=>document.querySelector<HTMLButtonElement>('.previewActions button:enabled')?.focus())
  }
  function retryPreview(){
    previewFailed.value=false
    focusActions()
  }
  // 浮层由主窗口渲染，添加操作交还给打开图片的分屏。
  function openPreview(images:string[],index:number) {
    previewAttach.value=images.length?attachPreview:undefined
    previewImages.value=images
    previewIndex.value=index
  }
  function openHistoryImages(ids:string[],index:number){
    openPreview(ids.map(id=>'/api/chat-image?id='+encodeURIComponent(id)),index)
  }
  // 单图入口和关闭操作同时重置上一次回复的图片列表。
  const lightbox = computed({
    get: () => previewImages.value[previewIndex.value] || '',
    set(src: string) {
      openPreview(src ? [src] : [],0)
    },
  })
  if(!state.paneID&&typeof document!=='undefined'){
    let previous:HTMLElement|null=null
    watch(()=>!!lightbox.value,open=>{
      if(open){
        previous=document.activeElement as HTMLElement|null
        focusActions()
      }else{
        const trigger=previous
        nextTick(()=>trigger?.isConnected&&trigger.focus({preventScroll:true}))
      }
    })
  }
  // 在当前回复内按展示顺序循环切图。
  function stepPreview(delta: number) {
    const count = previewImages.value.length
    if (count < 2) return
    closePopovers()
    previewIndex.value = (previewIndex.value + delta + count) % count
  }

  // 按原尺寸读取当前已展示的图片，缩放不影响复制和附件内容。
  async function previewPNG(img:HTMLImageElement){
    await img.decode()
    const canvas=document.createElement('canvas')
    canvas.width=img.naturalWidth
    canvas.height=img.naturalHeight
    const ctx=canvas.getContext('2d')
    if(!ctx)throw Error('无法创建画布')
    ctx.drawImage(img,0,0)
    return new Promise<Blob>((resolve,reject)=>
      canvas.toBlob(blob=>blob?resolve(blob):reject(Error('无法编码图片')),'image/png'))
  }
  async function attachPreview(img:HTMLImageElement){
    const target=draft.value,images=previewImages.value,index=previewIndex.value
    if(!target||active.value?.Detached)return showToast('当前对话不支持图片附件')
    if(target.loading)return showToast('附件正在加载，请稍后再试')
    const blob=await previewPNG(img)
    if(target!==draft.value||images!==previewImages.value||index!==previewIndex.value)return
    const added=await attach(blob)
    if(target!==draft.value||images!==previewImages.value||index!==previewIndex.value)return
    if(!added)return showToast(notice.value||'添加图片失败，请稍后重试')
    lightbox.value=''
    showToast('图片已添加到对话')
  }
  async function addPreview(){
    if(previewFailed.value||previewAdding.value||!previewImg.value||!previewAttach.value)return
    previewAdding.value=true
    try{
      await previewAttach.value(previewImg.value)
    }catch{
      showToast('无法读取图片，请重新打开后再试')
    }finally{previewAdding.value=false}
  }
  async function copyPreviewImage(img: HTMLImageElement) {
    try {
      const png = previewPNG(img)
      await navigator.clipboard.write([new ClipboardItem({'image/png': png})])
      showToast('图片已复制')
    } catch {
      showToast('复制图片失败，请检查剪贴板权限或下载原图')
    }
  }

  // 在消息菜单之前识别图片和图注，下载时沿用原文件名与格式。
  function previewContextMenu(e: MouseEvent) {
    const target = e.target as HTMLElement
    const img = target.closest('.chatPreview, .attachThumb')?.querySelector('img') || target.closest<HTMLImageElement>('.lightboxImg')
    if (!img) return
    e.preventDefault()
    e.stopPropagation()
    const src = img.src
    services.showContextMenu(e.clientX, e.clientY, [
      { label: '复制图片', icon: 'copy', run: () => void copyPreviewImage(img) },
      { label: '下载图片', icon: 'download', run: () => {
        const link = document.createElement('a')
        link.href = src
        link.download = new URL(src).searchParams.get('path')?.split('/').pop() || '图片'
        link.click()
      } },
    ])
  }
  // 捕获懒加载失败，保留图片名称并禁用放大。
  async function onPreviewError(e: Event) {
    const img = e.target as HTMLImageElement
    const button = img.closest<HTMLButtonElement>('button.chatPreview')
    if (!button) return
    button.disabled = true
    const label = document.createTextNode('图片加载失败')
    const url = new URL(img.src, location.href)
    img.replaceWith(label)
    button.title = img.alt || label.data
    if (url.origin !== location.origin || url.pathname !== '/api/chat-preview') return
    url.searchParams.set('resolve', '1')
    try {
      const response = await fetch(url)
      if (response.headers.get('X-Preview-Error') === 'missing') label.data = '图片不存在'
      else if ([403, 404].includes(response.status)) label.data = '图片不可访问'
      button.title = [img.alt, label.data].filter(Boolean).join(' · ')
    } catch { /* 网络异常时保留加载失败提示。 */ }
  }

  function handleKey(e:KeyboardEvent){
    if(e.key==='Tab'&&!state.paneID&&!services.ctxMenu.value.open){
      const buttons=Array.from(document.querySelectorAll<HTMLButtonElement>('.lightboxVeil button:enabled'))
      const i=buttons.findIndex(b=>b===document.activeElement)
      e.preventDefault()
      const next=e.shiftKey ? (i<=0?buttons.length-1:i-1) : (i+1)%buttons.length
      buttons[next]?.focus()
    }else if (e.key === 'Escape') {
      if (services.ctxMenu.value.open) closePopovers()
      else lightbox.value = ''
    } else if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
      e.preventDefault()
      stepPreview(e.key === 'ArrowLeft' ? -1 : 1)
    }
  }
  function dispose(){
    if(previewAttach.value===attachPreview)lightbox.value=''
  }
  return {
    lightbox,openPreview,openHistoryImages,handleKey,dispose,
    controls:{
      previewImages,previewIndex,stepPreview,previewContextMenu,previewImg,previewZoom,
      previewAdding,addPreview,onPreviewError,previewFailed,failPreview,retryPreview,
    },
  }
}
