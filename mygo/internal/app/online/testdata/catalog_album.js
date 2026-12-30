// The fixture exposes three native catalogs. Multisource wraps either QQ
// or NetEase. Search indexes main titles and credits, never aliases.
const pages = {};
for (const p of data) {
  if (p.source !== source && !(source === 'multisource' && p.source === 'netease')) continue;
  const prefix = p.source === source ? '' : 'netease:';
  const album = {...p.album, id: prefix + p.album.id};
  const tracks = p.tracks.map(t => ({...t, id: prefix + t.id, album}));
  pages[album.id] = {album, tracks};
}
function available(page) {
  const tracks = page.tracks.filter(t => t.id !== host.setting('omit'));
  return {album: {...page.album, trackCount: tracks.length}, tracks};
}
export function album({id}) { return available(pages[id]); }
export function search({query, kind, provider}) {
  if (host.setting('offline')) throw Error('unexpected search');
  const mode = provider || host.setting('searchMode') || 'qq';
  const page = available(Object.values(pages).find(p =>
    source !== 'multisource' || p.album.id.startsWith(mode + ':')));
  if (kind === 'albums') return {albums: query.includes(page.album.name) ? [page.album] : []};
  const words = query.toLowerCase().split(/\s+/);
  const tracks = page.tracks.filter(t => words.every(w =>
    (t.name + ' ' + t.artists[0].name).toLowerCase().includes(w)));
  return {tracks: tracks.reverse()};
}
export function qualities({id}) {
  if (!Object.values(pages).some(p => available(p).tracks.some(t => t.id === id)))
    throw Error('unknown native ID');
  return [{id: 'lossless', available: id !== host.setting('locked')}];
}
export function stream() { throw Error('unexpected stream request'); }
