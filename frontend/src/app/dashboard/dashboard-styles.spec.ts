// Checks on the shared dashboard rules in styles.css, which Karma loads
// globally. They pin findings from the redesign review that no component
// test reaches: which of two equally specific rules wins, and which layout
// rules may depend on :has().

function allRules(): CSSRule[] {
  const out: CSSRule[] = [];
  const walk = (rules: CSSRuleList) => {
    for (const r of Array.from(rules)) {
      out.push(r);
      if ('cssRules' in r) walk((r as CSSGroupingRule).cssRules);
    }
  };
  for (const sheet of Array.from(document.styleSheets)) {
    try { walk(sheet.cssRules); } catch { /* cross-origin sheet */ }
  }
  return out;
}

describe('dashboard shared styles', () => {
  let host: HTMLElement;

  beforeEach(() => {
    host = document.createElement('div');
    document.body.appendChild(host);
  });

  afterEach(() => host.remove());

  it('a secondary button on the header band has white text in light mode', () => {
    host.innerHTML = '<div class="dashboard-shell"><header class="page-header">'
      + '<button class="btn-secondary">Unduh</button></header></div>';
    const btn = host.querySelector('button')!;
    expect(getComputedStyle(btn).color).toBe('rgb(255, 255, 255)');
  });

  it('header actions wrap instead of running off a phone screen', () => {
    host.innerHTML = '<div class="header-actions"><button>a</button></div>';
    expect(getComputedStyle(host.firstElementChild!).flexWrap).toBe('wrap');
  });

  it('the card overlaps the band only where the band also grew to make room (:has)', () => {
    const overlap = allRules().filter((r): r is CSSStyleRule =>
      r instanceof CSSStyleRule
      && r.selectorText.includes('.page-header')
      && r.selectorText.includes('.glass-card')
      && r.style.marginTop.startsWith('-'));
    expect(overlap.length).toBeGreaterThan(0);
    for (const r of overlap) expect(r.selectorText).toContain(':has(');
  });
});
