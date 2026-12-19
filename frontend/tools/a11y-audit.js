// Verificação rápida de acessibilidade (M5). Sem dependências: rode no console do navegador,
// na tela aberta (já logado), ou cole com o DevTools. Devolve { counts, issues }.
// Confere: lang, título, <main>, ids duplicados, referências aria, imagens sem alt, controles sem nome,
// tabindex positivo, focável dentro de aria-hidden, níveis de título, contraste de texto (AA),
// alvo de toque < 24 px (falha, WCAG 2.5.8) e < 44 px (aviso) e rolagem horizontal.
// Não substitui leitor de tela nem teste com pessoas; mapa (Leaflet) fica de fora do contraste.
(() => {
  const issues = [];
  const add = (rule, el, extra) => issues.push({ rule, el: desc(el), ...(extra || {}) });
  const desc = (el) => {
    if (!el || !el.tagName) return '';
    let s = el.tagName.toLowerCase();
    if (el.id) s += '#' + el.id;
    if (el.className && typeof el.className === 'string') s += '.' + el.className.trim().split(/\s+/).slice(0, 2).join('.');
    const t = (el.getAttribute('aria-label') || el.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 40);
    return t ? `${s} "${t}"` : s;
  };
  const visible = (el) => {
    const r = el.getBoundingClientRect();
    const cs = getComputedStyle(el);
    return r.width > 0 && r.height > 0 && cs.visibility !== 'hidden' && cs.display !== 'none' && !el.closest('[hidden],[aria-hidden="true"]');
  };
  const byIds = (v) => (v || '').split(/\s+/).filter(Boolean).map((i) => document.getElementById(i));
  const name = (el) => {
    const lb = el.getAttribute('aria-labelledby');
    if (lb) return byIds(lb).map((e) => (e ? e.textContent : '')).join(' ').trim();
    const al = el.getAttribute('aria-label');
    if (al && al.trim()) return al.trim();
    if (['INPUT', 'SELECT', 'TEXTAREA'].includes(el.tagName)) {
      if (el.id) { const l = document.querySelector(`label[for="${CSS.escape(el.id)}"]`); if (l && l.textContent.trim()) return l.textContent.trim(); }
      const w = el.closest('label'); if (w && w.textContent.trim()) return w.textContent.trim();
      if (el.type === 'submit' || el.type === 'button') return (el.value || '').trim();
      return (el.getAttribute('title') || '').trim();
    }
    const imgs = [...el.querySelectorAll('img[alt]')].map((i) => i.alt).join(' ');
    return ((el.innerText || el.textContent || '') + ' ' + imgs + ' ' + (el.getAttribute('title') || '')).trim();
  };

  if (!document.documentElement.lang) add('html-sem-lang', document.documentElement);
  if (!document.title.trim()) add('sem-titulo', document.documentElement);
  if (!document.querySelector('main,[role=main]')) add('sem-main', document.body);

  const ids = {};
  document.querySelectorAll('[id]').forEach((e) => { ids[e.id] = (ids[e.id] || 0) + 1; });
  Object.entries(ids).filter(([, n]) => n > 1).forEach(([id]) => add('id-duplicado', document.getElementById(id)));
  document.querySelectorAll('[aria-labelledby],[aria-describedby],[aria-controls]').forEach((e) => {
    for (const a of ['aria-labelledby', 'aria-describedby', 'aria-controls'])
      if (e.hasAttribute(a) && byIds(e.getAttribute(a)).some((x) => !x)) add('aria-ref-quebrada', e, { attr: a });
  });

  document.querySelectorAll('img').forEach((i) => { if (!i.hasAttribute('alt') && getComputedStyle(i).display !== 'none' && !i.closest('[hidden],[aria-hidden="true"]')) add('img-sem-alt', i); });
  document.querySelectorAll('svg').forEach((s) => {
    if (!visible(s) || s.getAttribute('aria-hidden') === 'true' || s.closest('button,a,[role=button]')) return;
    if (s.getAttribute('role') === 'img' && !name(s)) add('svg-img-sem-nome', s);
  });

  const interactive = 'a[href],button,input:not([type=hidden]),select,textarea,[role=button],[role=link],[role=checkbox],[role=radio],[role=tab],[role=switch],[tabindex]';
  document.querySelectorAll(interactive).forEach((e) => {
    if (!visible(e)) return;
    const ti = parseInt(e.getAttribute('tabindex') || '0', 10);
    if (ti > 0) add('tabindex-positivo', e);
    if (e.matches('[tabindex]') && !e.matches('a[href],button,input,select,textarea,[role]') && ti >= 0) add('tabindex-sem-papel', e);
    if (!name(e)) add('controle-sem-nome', e);
    const r = e.getBoundingClientRect();
    const inline = e.tagName === 'A' && getComputedStyle(e).display === 'inline';
    if (!inline && (r.width < 24 || r.height < 24)) add('alvo-menor-24px', e, { size: `${Math.round(r.width)}x${Math.round(r.height)}` });
    else if (!inline && (r.width < 44 || r.height < 44)) add('alvo-menor-44px(aviso)', e, { size: `${Math.round(r.width)}x${Math.round(r.height)}` });
  });
  document.querySelectorAll('[aria-hidden="true"]').forEach((h) => {
    h.querySelectorAll('a[href],button,input,select,textarea,[tabindex]:not([tabindex="-1"])').forEach((f) => add('focavel-em-aria-hidden', f));
  });

  const hs = [...document.querySelectorAll('h1,h2,h3,h4,h5,h6')].filter(visible);
  if (!hs.some((h) => h.tagName === 'H1')) add('sem-h1', document.body);
  let prev = 0;
  hs.forEach((h) => { const l = +h.tagName[1]; if (prev && l > prev + 1) add('titulo-pula-nivel', h, { de: prev, para: l }); prev = l; });

  const parse = (c) => { const m = c.match(/rgba?\(([^)]+)\)/); if (!m) return null; const p = m[1].split(/[ ,/]+/).filter(Boolean).map(Number); return { r: p[0], g: p[1], b: p[2], a: p.length > 3 ? p[3] : 1 }; };
  const lum = ({ r, g, b }) => { const f = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }; return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b); };
  const blend = (top, bot) => ({ r: top.r * top.a + bot.r * (1 - top.a), g: top.g * top.a + bot.g * (1 - top.a), b: top.b * top.a + bot.b * (1 - top.a), a: 1 });
  const bgOf = (el) => {
    const layers = [];
    for (let e = el; e; e = e.parentElement) {
      const cs = getComputedStyle(e);
      if (cs.backgroundImage && cs.backgroundImage !== 'none') return null;
      const c = parse(cs.backgroundColor); if (c && c.a > 0) { layers.push(c); if (c.a >= 1) break; }
    }
    let base = { r: 255, g: 255, b: 255, a: 1 };
    for (let i = layers.length - 1; i >= 0; i--) base = blend(layers[i], base);
    return base;
  };
  const seen = new Set();
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const el = n.parentElement; if (!el || seen.has(el) || !n.textContent.trim() || !visible(el)) continue;
    if (el.closest('.leaflet-container')) continue;
    seen.add(el);
    const cs = getComputedStyle(el);
    const fg = parse(cs.color); const bg = bgOf(el); if (!fg || !bg) continue;
    const c = blend({ ...fg, a: fg.a * parseFloat(cs.opacity || '1') }, bg);
    const L1 = lum(c), L2 = lum(bg); const ratio = (Math.max(L1, L2) + 0.05) / (Math.min(L1, L2) + 0.05);
    const px = parseFloat(cs.fontSize); const bold = parseInt(cs.fontWeight, 10) >= 700;
    const need = px >= 24 || (bold && px >= 18.66) ? 3 : 4.5;
    const disabled = el.closest('button:disabled,input:disabled,[aria-disabled="true"]');
    if (ratio < need && !disabled) add('contraste', el, { ratio: +ratio.toFixed(2), need, fg: cs.color, px });
  }
  const sw = document.documentElement.scrollWidth, vw = document.documentElement.clientWidth;
  if (sw > vw + 1) add('rolagem-horizontal', document.documentElement, { sw, vw });
  const counts = {}; issues.forEach((i) => { counts[i.rule] = (counts[i.rule] || 0) + 1; });
  return { url: location.pathname, width: innerWidth, counts, issues: issues.slice(0, 60) };
})()
