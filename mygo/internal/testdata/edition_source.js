// Public metadata only. The full selection and a subset of the multi-disc
// soundtrack retain native numbering, conflicting credits and repeated IDs.
const pages={},lists={},queue=[];
const people=names=>names.map(name=>({name}));
function track([id,name,names,duration,disc,trackNo],album,tag=""){
  return {id:tag+id,name,artists:people(names),album,duration,disc,trackNo};
}
for (const [aid,[provider,name,artist,released,rows]] of Object.entries(data.pages)){
  if(source!=="multisource" ? provider!==source : provider==="kugou-lite") continue;
  const tag=source==="multisource"&&provider==="netease"?"netease:":"";
  const album={id:tag+aid,name,artists:people([artist]),released,trackCount:rows.length};
  pages[album.id]={album,tracks:rows.map(row=>track(row,album,tag))};
}
for(const row of data.queue)queue.push(track(row,{id:row[6],name:row[7]}));
function entries(provider){
 return Object.values(pages).filter(p=>!provider||p.album.id.startsWith(provider+":"));
}
// Withdraw the native recording everywhere, including rows with alternate credits.
function available(page) {
 const missing=host.setting("omit");
 if(!page||!missing)return page;
 const tracks=page.tracks.filter(t=>t.id.split("|")[0]!==missing);
 return {album:{...page.album,trackCount:tracks.length},tracks};
}
export function album({id}){return available(pages[id])}
export function search({kind,provider,query}){
 if(host.setting("offline"))throw Error("unexpected network request");
 const mode=provider||host.setting("searchMode"); const all=entries(mode==="auto"?"qq":mode).map(available);
 if(kind==="albums")return {albums:all.map(p=>p.album)};
 if(source==="kugou-lite")return {tracks:all.flatMap(p=>p.tracks)};
 return {tracks:[...(host.setting("omit")?all.flatMap(p=>p.tracks):[]),{id:"qq:001iwGnV07eTsF",name:'カッシーワ "英傑リーバルの詩" (片段版)',artists:people(["岩田恭明"]),duration:44000}]};
}
export function qualities(){return [{id:"lossless",available:true}]}
export function stream(){}
function native(id){
 return [...queue.filter(()=>source==="kugou-lite"),...entries().flatMap(p=>p.tracks)].find(t=>t.id===id);
}
export function playlist({id}){
 const prefix=id.includes(":")?id.split(":")[0]:"";
 const n=Number(id.split("-").pop());
 const provider=prefix||source;
 const expected=(prefix==="netease"?"netease:":"")+data.ids[provider][n];
 const list=lists[id]||={tracks:[native(expected)],writes:0};
 return {id,name:"Shared",mine:true,subtitle:String(list.writes),trackCount:list.tracks.length,tracks:list.tracks};
}
export function addToPlaylist({id,trackIds,externalTracks}){
 const list=lists[id], e=externalTracks?.[0];
 const t=e&&source==="kugou-lite"?{id:"cloud-"+list.writes,name:e.name,album:{name:e.album,id:e.albumId},
  artists:e.artistItems,duration:e.duration,fallback:{source:e.source,id:e.id}}:native(trackIds[0]);
 if(!t)throw Error("unknown ID");
 list.tracks.push(t);list.writes++;
}
export function removeFromPlaylist({id,trackIds}){
 const list=lists[id], i=list.tracks.findIndex(t=>t.id===trackIds[0]);
 if(i<0)throw Error("not present");
 list.tracks.splice(i,1);list.writes++;
}
