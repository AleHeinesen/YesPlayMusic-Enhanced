// The host supplies source, synthetic and catalog. The latter contains only
// release metadata and the IDs of the tracks under test. No network or login.
const pages = {}, lists = {}, years = [2015, 2019, 2020, 2024];
const prefixes = source === "multisource" ? ["qq:", "netease:"] : [""];
for (const prefix of prefixes) {
  const provider = prefix.slice(0,-1) || source;
  for (const year of years) {
    let row = catalog[provider]?.[year];
    if (synthetic) {
      // Identical song, album, artist, position and duration across releases.
      const stem = (provider === "qq" ? "qq:" : "") + provider + year;
      const titles = ["Orbit", ...[1,2,3,4,5].map(n => "Side "+year+" "+n)];
      row = [stem+"al","Winter",year+"-10-25","Nova",stem+"tr","Nova",
             titles.map((name,i) => [name,180000+i*5000,i+1])];
    }
    if (!row) continue;
    const [aid,name,released,artist,tid,singer,rows] = row;
    const tag = prefix === "netease:" ? prefix : "";
    const album = {id:tag+aid,name,released,artists:[{name:artist}],trackCount:rows.length};
    const tracks = rows.map(([title,duration,trackNo],i) => ({
      id:tag+((title.startsWith("SPÏKA") || title==="Orbit") ? tid : aid+"-"+i),
      name:title,artists:[{name:singer}],duration,trackNo,album,
      year:source==="kugou-lite" ? 0 : year
    }));
    pages[album.id] = {album,tracks,prefix,year,song:tracks.find(v=>v.id===tag+tid)};
  }
}
// Two equal-length recordings, a spelling change and a catalog that
// credits the album owner on every song. Track search only finds an edit.
function soundtrack(prefix) {
  const flat = source==="kugou-lite", qq = prefix==="qq:";
  const owner={name:"森下弘生"}, composer={name:"金﨑猛"};
  const album={id:prefix+"ost", name:"風花雪月 オリジナル・サウンドトラック"+(qq?" (游戏原声带)":""),
               artists:flat?[owner]:[owner,composer], released:"2021-02-27"};
  const tracks=Array.from({length:18},(_,i)=>({
    id:album.id+i, album, name:i===4?(flat||qq?"鷺獅子たちの蒼穹":"鷲獅子たちの蒼穹"):i===14?"天と地の境界":"風の物語 "+i,
    artists:flat||i%2?[owner]:[composer], duration:i===4||i===14?(flat?365505:365453):100000+i*1000,
    trackNo:flat?0:qq?i+1:i%9+1, disc:flat||qq?0:Math.floor(i/9)+1
  }));
  return {album,tracks,prefix};
}
export function album({id}) {
  return id.endsWith("ost") ? soundtrack(id.slice(0,-3)) : pages[id];
}
function compact(t, sparse) {
  return {...t,year:0,trackNo:0,album:{name:t.album.name,id:sparse?"":t.album.id}};
}
export function search({kind,provider,query}) {
  if (query.includes("風花雪月") || query.includes("境界") || query.includes("蒼穹")) {
    const prefix=provider?provider+":":"";
    return kind==="albums" ? {albums:[soundtrack(prefix).album]} :
      {tracks:[{id:prefix+"short",name:"鷺獅子たちの蒼穹",album:{id:prefix+"old",name:"Selection"},artists:[{name:"金﨑猛"}],duration:184840}]};
  }
  const rows = Object.values(pages).filter(p=>!provider||p.prefix===provider+":");
  return kind==="albums" ? {albums:rows.map(p=>p.album)}
    : {tracks:rows.map(p=>compact(p.song,false))};
}
export function playlist({id}) {
  const prefix = prefixes.find(x=>id.startsWith(x));
  const [year,mode] = id.slice(prefix.length).split("-");
  const initial = mode==="soundtrack" ? {song:soundtrack(prefix).tracks[Number(year)]} : Object.values(pages).find(p=>p.prefix===prefix && String(p.year)===year);
  const list = lists[id] ||= {tracks:[compact(initial.song,mode==="sparse")],writes:0};
  return {id,name:"Shared",subtitle:String(list.writes),mine:true,trackCount:list.tracks.length,tracks:list.tracks};
}
export function addToPlaylist({id,trackIds,externalTracks}) {
  const list = lists[id];
  ++list.writes;
  if (externalTracks?.length && source==="kugou-lite") {
    const e = externalTracks[0];
    list.tracks.push({id:"cloud-"+list.writes,name:e.name,duration:e.duration,
       album:{id:e.albumId,name:e.album},artists:e.artistItems,fallback:{source:e.source,id:e.id}});
    return;
  }
  if (id.includes("-soundtrack-")) {
    const track=soundtrack(prefixes.find(x=>id.startsWith(x))).tracks.find(v=>v.id===trackIds[0]);
    if (!track || trackIds.length!==1) throw Error("wrong native soundtrack ID");
    list.tracks.push(compact(track,false));
    return;
  }
  const page = Object.values(pages).find(p=>p.song.id===trackIds[0] && id.startsWith(p.prefix));
  if (!page || trackIds.length!==1) throw Error("wrong destination ID");
  list.tracks.push(compact(page.song,false));
}

export function removeFromPlaylist({id,trackIds}) {
  const list = lists[id];
  const index = list.tracks.findIndex(t => t.id === trackIds[0]);
  if (index < 0 || trackIds.length !== 1) throw Error("wrong row to remove");
  list.tracks.splice(index,1);
  ++list.writes;
}
