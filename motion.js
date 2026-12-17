// Progressive enhancement: observe existing content, never hide it while waiting.
(() => {
  const root = document.documentElement;
  const theme = root.dataset.atmosphere;
  if (!theme || !window.matchMedia || !window.IntersectionObserver) return;
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');
  const arena = theme === 'arena';
  const entries = arena ? '.intro h1,.guide h1,.architecture-flow' :
    'h1,h2,.hero-description,.hero-lead,.section-label,.project-card,.credit-card,.version-card,.show-card,.latest-test,main article.card,.feedback-hero p,.support-card>p,main .eyebrow';
  const decor = '.art-spark,.art-orbit,.art-card,.oot-art-orbit,.status-dot,.timeline-dot,.oot-state-dot,.hero-art i,.hero .dot,.intro svg.stack,section.isolate .absolute.rounded-full';
  const selector = entries + ',' + decor;
  const seen = new WeakSet();
  const active = new Set();
  const runs = new Set();
  const strip = document.createElement('div');
  strip.className = 'atmosphere';
  strip.setAttribute('aria-hidden', 'true');
  const observer = new IntersectionObserver(items => {
    for (const {target: el, isIntersecting} of items) {
      if (reduced.matches || !el.isConnected) continue;
      if (el.matches(decor)) {
        el.toggleAttribute('data-drift', isIntersecting);
        if (isIntersecting) active.add(el);
        else active.delete(el);
      } else if (isIntersecting && !seen.has(el)) {
        seen.add(el);
        observer.unobserve(el);
        if (!el.animate || el.matches(':focus-within') || el.closest('dialog,[aria-live],[role="dialog"]')) continue;
        const animation = el.animate([
          {opacity: .76, transform: 'translateY(11px)'},
          {opacity: 1, transform: 'translateY(0)'}
        ], {duration: 530, easing: 'cubic-bezier(.17,.75,.22,1)'});
        runs.add(animation);
        animation.onfinish = animation.oncancel = () => runs.delete(animation);
      }
    }
  }, {threshold: 0});
  function scan(node) {
    if (node.nodeType !== 1) return;
    if (node.matches(selector) && !seen.has(node)) observer.observe(node);
    node.querySelectorAll(selector).forEach(el => {
      if (!seen.has(el)) observer.observe(el);
    });
  }
  // React screens and SETLIST hashes replace sections without a page load.
  const changes = new MutationObserver(records => {
    for (const r of records) {
      r.addedNodes.forEach(scan);
      r.removedNodes.forEach(node => {
        if (node.nodeType !== 1 || node.isConnected) return;
        observer.unobserve(node);
        node.querySelectorAll(selector).forEach(el => observer.unobserve(el));
      });
    }
    for (const el of active) if (!el.isConnected) active.delete(el);
  });
  function update() {
    changes.disconnect();
    observer.disconnect();
    active.forEach(el => el.removeAttribute('data-drift'));
    active.clear();
    runs.forEach(a => a.cancel());
    runs.clear();
    strip.remove();
    if (reduced.matches || document.hidden) return;
    document.body.append(strip);
    scan(document.body);
    if (['arena','shop','stage'].includes(theme)) {
      changes.observe(document.querySelector('#root, #app') || document.body, {childList:true,subtree:true});
    }
  }
  reduced.addEventListener('change',update);
  document.addEventListener('visibilitychange',update);
  update();
})();
