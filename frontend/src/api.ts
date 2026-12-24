export async function api<T>(path:string,method='GET',data?:unknown):Promise<T>{
 const token=sessionStorage.getItem('cachemeifyoucan-token');
 const response=await fetch(`/api/${path}`,{method,headers:{'Content-Type':'application/json',...(token?{Authorization:`Bearer ${token}`}:{})},body:data===undefined?undefined:JSON.stringify(data)});
 if(!response.ok){let message=`HTTP ${response.status}`;try{message=(await response.json()).error||message}catch{/* Preserve HTTP status for non-JSON gateway errors. */}throw new Error(message)}
 return response.json() as Promise<T>;
}
export function download(name:string,value:unknown){const blob=new Blob([typeof value==='string'?value:JSON.stringify(value,null,2)],{type:typeof value==='string'?'text/csv':'application/json'});const url=URL.createObjectURL(blob);const a=document.createElement('a');a.href=url;a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(url),1000)}
export async function downloadArtifact(path:string,name:string){
 const token=sessionStorage.getItem('cachemeifyoucan-token');
 const response=await fetch(`/api/${path}`,{headers:token?{Authorization:`Bearer ${token}`}:{}});
 if(!response.ok){const error=await response.json().catch(()=>({error:'Download unavailable'}));throw new Error(error.error||'Download unavailable')}
 const url=URL.createObjectURL(await response.blob());const link=document.createElement('a');link.href=url;link.download=name;link.click();setTimeout(()=>URL.revokeObjectURL(url),1000);
}
export const bytes=(n:number)=>n>=1048576?`${(n/1048576).toFixed(1)} MB`:n>=1024?`${(n/1024).toFixed(1)} KB`:`${n} B`;
export const seconds=(n:number)=>n>=60?`${(n/60).toFixed(1)} min`:n>=1?`${n.toFixed(2)} s`:`${(n*1000).toFixed(1)} ms`;
export const label=(s:string)=>s.replaceAll('_',' ').replaceAll('-',' ');
