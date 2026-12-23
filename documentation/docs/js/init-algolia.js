(() => {
  'use strict';

  const ALGOLIA_CONFIG = {
    appId: 'QPF6EL892Z',
    apiKey: '72ae01e59f74373372979e09001708fb',
    indexName: 'percona_docs_pages',
    urlPrefix: 'https://docs.percona.com/percona-monitoring-and-management/',
    scopeLabel: 'Percona Monitoring and Management',
    placeholder: 'Search',
    resultsPage: 'search-results.html',
    preferredVersion: '3',
    alwaysShowFieldOn: '(min-width: 769px)',
    popupResults: 10,
    resultsPerPage: 20,
  };

  const PRODUCT_ABBREVIATIONS = {
    pxb: 'Percona XtraBackup',
    pxc: 'Percona XtraDB Cluster',
    psmdb: 'Percona Server for MongoDB',
    pbm: 'Percona Backup for MongoDB',
    pmm: 'Percona Monitoring and Management',
    pt: 'Percona Toolkit',
  };

  const SEARCH_ENDPOINT =
    `https://${ALGOLIA_CONFIG.appId}-dsn.algolia.net/1/indexes/` +
    `${encodeURIComponent(ALGOLIA_CONFIG.indexName)}/query`;

  const MAX_HITS = 1000;
  const MAX_QUERY_BYTES = 512;
  const HIGHLIGHT_START = '\u0002';
  const HIGHLIGHT_END = '\u0003';
  const DEBOUNCE_MS = 200;
  const SEARCH_LABEL = ALGOLIA_CONFIG.placeholder.replace(/\.+$/, '');

  const SEARCH_ICON =
    '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" ' +
    'stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
    '<circle cx="11" cy="11" r="7"></circle><line x1="21" y1="21" x2="16.65" y2="16.65"></line></svg>';

  function createElement(tag, className, text) {
    const element = document.createElement(tag);
    if (className) element.className = className;
    if (text !== undefined) element.textContent = text;
    return element;
  }

  function openInNewTab(link) {
    link.target = '_blank';
    link.rel = 'noopener';
  }

  function plural(count) {
    return `${count} result${count === 1 ? '' : 's'}`;
  }

  function siteRoot() {
    try {
      const config = JSON.parse(document.getElementById('__config').textContent);
      return new URL(`${config.base}/`, window.location.href);
    } catch {
      return new URL('./', window.location.href);
    }
  }

  const RESULTS_PAGE = new URL(ALGOLIA_CONFIG.resultsPage, siteRoot()).pathname;

  function resultsPageUrl(query, page) {
    const params = new URLSearchParams({ q: query });
    if (page > 0) params.set('p', String(page + 1));
    return `${RESULTS_PAGE}?${params}`;
  }

  function expandQuery(query) {
    let product = null;
    const expanded = (query || '')
      .split(/\s+/)
      .map((word) => {
        const key = word.toLowerCase();
        if (!Object.prototype.hasOwnProperty.call(PRODUCT_ABBREVIATIONS, key)) return word;
        const fullName = PRODUCT_ABBREVIATIONS[key];
        product = fullName;
        return fullName;
      })
      .join(' ');
    return { expanded, product };
  }

  function productOf(title) {
    const i = (title || '').lastIndexOf(' - ');
    return i > 0 ? title.slice(i + 3) : '';
  }

  function isInScope(hit) {
    return Boolean(hit.url) && hit.url.startsWith(ALGOLIA_CONFIG.urlPrefix);
  }

  function versionOf(url) {
    const path = url.replace(ALGOLIA_CONFIG.urlPrefix, '');
    return path.split('/').find((part) => /^\d+(\.\d+)*(\.x)?$/.test(part)) || '';
  }

  function compareVersionsDesc(a, b) {
    const pa = a.split('.').map((n) => parseInt(n, 10) || 0);
    const pb = b.split('.').map((n) => parseInt(n, 10) || 0);
    for (let i = 0; i < Math.max(pa.length, pb.length); i += 1) {
      const diff = (pb[i] || 0) - (pa[i] || 0);
      if (diff) return diff;
    }
    return 0;
  }

  function titleKey(hit) {
    const version = versionOf(hit.url);
    let title = (hit.title || hit.url).trim();
    if (version && title.endsWith(` ${version}`)) title = title.slice(0, -version.length - 1);
    return title.toLowerCase();
  }

  function groupVersions(hits) {
    const groups = new Map();
    hits.forEach((hit) => {
      const key = titleKey(hit);
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(hit);
    });

    return [...groups.values()].map((group) => {
      const sorted = [...group].sort((a, b) =>
        compareVersionsDesc(versionOf(a.url), versionOf(b.url))
      );
      const main =
        sorted.find((hit) => versionOf(hit.url) === ALGOLIA_CONFIG.preferredVersion) || sorted[0];
      const versions = sorted
        .map((hit) => ({ version: versionOf(hit.url), url: hit.url, isMain: hit === main }))
        .filter((item) => item.version);
      return { ...main, versions: versions.length > 1 ? versions : [] };
    });
  }

  function fitQuery(text) {
    const { read } = new TextEncoder().encodeInto(text, new Uint8Array(MAX_QUERY_BYTES));
    return text.slice(0, read);
  }

  async function searchDocs(query) {
    const { expanded, product } = expandQuery(query);
    const queryText = fitQuery(expanded) === expanded ? expanded : fitQuery(query);

    const response = await fetch(SEARCH_ENDPOINT, {
      method: 'POST',
      headers: {
        'X-Algolia-Application-Id': ALGOLIA_CONFIG.appId,
        'X-Algolia-API-Key': ALGOLIA_CONFIG.apiKey,
      },
      body: JSON.stringify({
        query: queryText,
        hitsPerPage: MAX_HITS,
        attributesToRetrieve: ['title', 'url', 'image'],
        attributesToHighlight: ['title'],
        attributesToSnippet: ['description:30'],
        highlightPreTag: HIGHLIGHT_START,
        highlightPostTag: HIGHLIGHT_END,
      }),
    });
    if (!response.ok) throw new Error(`Algolia returned ${response.status}`);

    const data = await response.json();
    let results = groupVersions(data.hits.filter(isInScope));
    if (product) {
      results = [
        ...results.filter((hit) => productOf(hit.title) === product),
        ...results.filter((hit) => productOf(hit.title) !== product),
      ];
    }
    const queryWords = [...new Set(queryText.toLowerCase().split(/\s+/).filter(Boolean))]
      .sort((a, b) => b.length - a.length);
    results.forEach((hit) => {
      hit.queryWords = queryWords;
    });
    return { results, total: results.length };
  }

  function renderVersions(versions) {
    const row = createElement('div', 'hit-versions');
    row.append('Versions: ');
    versions.forEach(({ version, url, isMain }) => {
      const link = createElement('a', isMain ? 'latest' : '', version);
      link.href = url;
      openInNewTab(link);
      row.append(link);
    });
    return row;
  }

  function escapeRegExp(text) {
    return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  }

  function markWords(text, words) {
    if (!words?.length) return text;
    const pattern = new RegExp(`(^|[^\\p{L}\\p{N}])(${words.map(escapeRegExp).join('|')})`, 'giu');
    return text.replace(pattern, `$1${HIGHLIGHT_START}$2${HIGHLIGHT_END}`);
  }

  function highlighted(value, words) {
    return value.includes(HIGHLIGHT_START) ? value : markWords(value, words);
  }

  function appendHighlighted(element, value) {
    value.split(HIGHLIGHT_START).forEach((part, index) => {
      const end = part.indexOf(HIGHLIGHT_END);
      if (index === 0 || end === -1) {
        element.append(part.replaceAll(HIGHLIGHT_END, ''));
        return;
      }
      element.append(createElement('mark', '', part.slice(0, end)), part.slice(end + 1));
    });
  }

  function renderHit(hit) {
    const item = createElement('li', 'ais-Hits-item');
    const link = createElement('a', 'hit-link');
    link.href = hit.url;
    openInNewTab(link);

    if (hit.image) {
      const imageWrap = createElement('div', 'c_img');
      const image = createElement('img');
      image.src = hit.image;
      image.alt = '';
      image.loading = 'lazy';
      image.addEventListener('error', () => imageWrap.remove());
      imageWrap.append(image);
      link.append(imageWrap);
    }

    const title = createElement('div', 'row1');
    appendHighlighted(title, highlighted(hit._highlightResult?.title?.value || hit.title || hit.url, hit.queryWords));

    const description = createElement('div', 'c_desc');
    appendHighlighted(description, highlighted(hit._snippetResult?.description?.value || '', hit.queryWords));

    const body = createElement('div', 'c_body');
    body.append(title, description);
    link.append(body);
    item.append(link);

    if (hit.versions.length) item.append(renderVersions(hit.versions));
    return item;
  }

  function renderHitList(hits) {
    const list = createElement('ol', 'ais-Hits-list');
    hits.forEach((hit) => list.append(renderHit(hit)));
    const wrap = createElement('div', 'ais-Hits');
    wrap.append(list);
    return wrap;
  }

  function initHeaderSearch() {
    const container = document.getElementById('docsearch');
    if (!container) return;

    const root = createElement('div', 'topbar-search');
    root.innerHTML = `
      <button type="button" class="search-icon-btn" aria-label="Open search">${SEARCH_ICON}</button>
      <div class="search-input-wrap">
        <form class="ais-SearchBox-form" role="search" novalidate>
          <input class="ais-SearchBox-input" type="search" name="q"
            autocomplete="off" autocorrect="off" autocapitalize="off" spellcheck="false" maxlength="512"
            role="combobox" aria-expanded="false" aria-controls="search-popup" aria-autocomplete="list">
        </form>
        <button type="button" class="search-collapse-btn" aria-label="Clear search">×</button>
      </div>
      <div class="search-overlay" aria-hidden="true"></div>
      <div class="sr-only" aria-live="polite"></div>
      <div id="search-popup" class="search-popup" role="region" aria-label="Search suggestions">
        <div class="results active" role="tabpanel"><div class="hits"></div></div>
        <div class="popup-footer">
          <span class="popup-summary"></span>
          <a class="see-all-link" href="#"></a>
        </div>
      </div>`;
    container.prepend(root);

    const iconButton = root.querySelector('.search-icon-btn');
    const inputWrap = root.querySelector('.search-input-wrap');
    const form = root.querySelector('form');
    const input = root.querySelector('.ais-SearchBox-input');
    const closeButton = root.querySelector('.search-collapse-btn');
    const liveRegion = root.querySelector('[aria-live]');
    const overlay = root.querySelector('.search-overlay');
    const popup = root.querySelector('.search-popup');
    const resultsPanel = root.querySelector('.results');
    const hitsContainer = root.querySelector('.hits');
    const summary = root.querySelector('.popup-summary');
    const seeAll = root.querySelector('.see-all-link');

    input.placeholder = ALGOLIA_CONFIG.placeholder;
    input.setAttribute('aria-label', SEARCH_LABEL);
    openInNewTab(seeAll);

    let requestId = 0;
    let debounceTimer = null;
    let activeIndex = -1;
    let shownQuery = '';

    const alwaysOpenQuery = ALGOLIA_CONFIG.alwaysShowFieldOn
      ? window.matchMedia(ALGOLIA_CONFIG.alwaysShowFieldOn)
      : null;
    const isAlwaysOpen = () => root.classList.contains('always-open');
    const isExpanded = () => root.classList.contains('expanded');
    const isPopupOpen = () => popup.classList.contains('open');
    const resultLinks = () => [...hitsContainer.querySelectorAll('.hit-link')];

    function updatePositions() {
      const header = document.querySelector('.md-header') || container;
      const headerBottom = header.getBoundingClientRect().bottom;
      root.style.setProperty('--search-drop-top', `${headerBottom + 8}px`);
      const wrapBottom = inputWrap.getBoundingClientRect().bottom;
      root.style.setProperty('--search-popup-top', `${wrapBottom + (isAlwaysOpen() ? 0 : 8)}px`);

      const pageWidth = document.documentElement.clientWidth;
      const rootRight = root.getBoundingClientRect().right;
      const expandedWidth = Math.max(0, Math.min(688, Math.round(rootRight) - 16));
      root.style.setProperty('--search-field-expanded', `${expandedWidth}px`);
      const popupWidth = isAlwaysOpen() ? expandedWidth : Math.min(680, pageWidth - 32);
      const rightGap = pageWidth - rootRight;
      const popupRight = Math.max(16, Math.min(rightGap, pageWidth - 16 - popupWidth));
      root.style.setProperty('--search-popup-right', `${popupRight}px`);
      root.style.setProperty('--search-popup-width', `${popupWidth}px`);

      const viewport = window.visualViewport;
      const visibleBottom = viewport ? viewport.offsetTop + viewport.height : window.innerHeight;
      root.style.setProperty('--search-visible-bottom', `${visibleBottom}px`);
    }

    function setActive(index) {
      const links = resultLinks();
      links.forEach((link) => link.classList.remove('is-active'));
      activeIndex = index;
      if (index >= 0 && links[index]) {
        links[index].id = links[index].id || `search-hit-${index}`;
        links[index].classList.add('is-active');
        links[index].scrollIntoView({ block: 'nearest' });
        input.setAttribute('aria-activedescendant', links[index].id);
      } else {
        input.removeAttribute('aria-activedescendant');
      }
    }

    function openPopup() {
      updatePositions();
      popup.classList.add('open');
      root.classList.add('popup-open');
      input.setAttribute('aria-expanded', 'true');
    }

    function cancelPendingSearch() {
      clearTimeout(debounceTimer);
      requestId++;
    }

    function closePopup() {
      cancelPendingSearch();
      popup.classList.remove('open');
      root.classList.remove('popup-open');
      input.setAttribute('aria-expanded', 'false');
      setActive(-1);
    }

    function expand() {
      if (isExpanded()) {
        input.focus();
        return;
      }
      root.classList.add('expanded');
      updatePositions();
      input.focus();
      if (input.value.trim()) openPopup();
    }

    function collapse() {
      closePopup();
      if (isAlwaysOpen()) {
        input.blur();
        return;
      }
      root.classList.remove('expanded');
      iconButton.focus();
    }

    function applyLayout() {
      const alwaysOpen = alwaysOpenQuery?.matches ?? false;
      root.classList.toggle('always-open', alwaysOpen);
      if (alwaysOpen) {
        root.classList.add('expanded');
      } else if (!input.value && document.activeElement !== input) {
        root.classList.remove('expanded');
      }
      updatePositions();
    }

    function showResults(query, { results, total }) {
      const hits = results.slice(0, ALGOLIA_CONFIG.popupResults);

      hitsContainer.replaceChildren();
      resultsPanel.classList.toggle('no-results', hits.length === 0);
      if (hits.length) hitsContainer.append(renderHitList(hits));
      resultsPanel.scrollTop = 0;
      activeIndex = -1;
      shownQuery = query;

      summary.textContent = `${plural(total)} in ${ALGOLIA_CONFIG.scopeLabel}`;
      seeAll.textContent = `See all ${plural(total)} →`;
      seeAll.href = resultsPageUrl(query, 0);
      seeAll.hidden = total === 0;
      liveRegion.textContent = `${plural(total)} in ${ALGOLIA_CONFIG.scopeLabel}.`;
    }

    function showError() {
      hitsContainer.replaceChildren();
      resultsPanel.classList.add('no-results');
      shownQuery = '';
      summary.textContent = 'Search is not available right now.';
      seeAll.hidden = true;
    }

    async function runSearch(query) {
      const id = ++requestId;
      try {
        const data = await searchDocs(query);
        if (id !== requestId) return;
        showResults(query, data);
      } catch (error) {
        if (id !== requestId) return;
        showError();
        console.error(error);
      }
      openPopup();
    }

    input.addEventListener('input', () => {
      const query = input.value.trim();
      root.classList.toggle('has-query', input.value !== '');
      cancelPendingSearch();
      setActive(-1);
      if (!query) {
        closePopup();
        return;
      }
      debounceTimer = setTimeout(() => {
        if (query === shownQuery && isPopupOpen()) return;
        runSearch(query);
      }, DEBOUNCE_MS);
    });

    input.addEventListener('focus', () => {
      updatePositions();
      const query = input.value.trim();
      if (!query) return;
      if (query === shownQuery && hitsContainer.childElementCount) openPopup();
      else runSearch(query);
    });

    overlay.addEventListener('click', (event) => {
      event.stopPropagation();
      closePopup();
      input.blur();
    });

    input.addEventListener('keydown', (event) => {
      const links = resultLinks();
      if (event.key === 'ArrowDown' && links.length) {
        event.preventDefault();
        if (!isPopupOpen()) openPopup();
        setActive(Math.min(activeIndex + 1, links.length - 1));
      } else if (event.key === 'ArrowUp' && links.length) {
        event.preventDefault();
        setActive(Math.max(activeIndex - 1, -1));
      } else if (event.key === 'Escape') {
        event.preventDefault();
        if (isPopupOpen()) closePopup();
        else collapse();
      }
    });

    form.addEventListener('submit', (event) => {
      event.preventDefault();
      const links = resultLinks();
      if (activeIndex >= 0 && links[activeIndex]) {
        window.open(links[activeIndex].href, '_blank', 'noopener');
        return;
      }
      const query = input.value.trim();
      if (query) window.location.href = resultsPageUrl(query, 0);
    });

    iconButton.addEventListener('click', (event) => {
      event.stopPropagation();
      if (isExpanded()) input.focus();
      else expand();
    });

    closeButton.addEventListener('click', (event) => {
      event.stopPropagation();
      input.value = '';
      root.classList.remove('has-query');
      shownQuery = '';
      cancelPendingSearch();
      hitsContainer.replaceChildren();
      if (isAlwaysOpen()) {
        closePopup();
        input.focus();
      } else {
        collapse();
      }
    });

    document.addEventListener('click', (event) => {
      if (!root.contains(event.target)) closePopup();
    });

    document.addEventListener('keydown', (event) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault();
        expand();
      }
    });

    const repositionIfExpanded = () => {
      if (isExpanded()) updatePositions();
    };

    applyLayout();
    alwaysOpenQuery?.addEventListener('change', applyLayout);
    window.addEventListener('resize', repositionIfExpanded);
    window.addEventListener('scroll', repositionIfExpanded, { passive: true });
    window.visualViewport?.addEventListener('resize', repositionIfExpanded);
    window.visualViewport?.addEventListener('scroll', repositionIfExpanded);
  }

  function renderPagination(query, page, pageCount) {
    const nav = createElement('nav', 'search-page-pagination');
    nav.setAttribute('aria-label', 'Search results pages');
    if (pageCount <= 1) return nav;

    const addPage = (label, target, isCurrent) => {
      if (isCurrent) {
        const current = createElement('span', 'page current', label);
        current.setAttribute('aria-current', 'page');
        nav.append(current);
        return;
      }
      const link = createElement('a', 'page', label);
      link.href = resultsPageUrl(query, target);
      nav.append(link);
    };

    if (page > 0) addPage('← Previous', page - 1, false);

    const first = Math.max(0, Math.min(page - 2, pageCount - 5));
    const last = Math.min(pageCount - 1, first + 4);
    for (let p = first; p <= last; p += 1) addPage(String(p + 1), p, p === page);

    if (page < pageCount - 1) addPage('Next →', page + 1, false);
    return nav;
  }

  async function initResultsPage() {
    const container = document.getElementById('algolia-results');
    if (!container) return;

    const params = new URLSearchParams(window.location.search);
    const query = (params.get('q') || '').trim();
    const page = Math.max(0, (parseInt(params.get('p'), 10) || 1) - 1);

    container.classList.add('search-page');

    if (query) {
      const heading = document.querySelector('.md-content h1');
      if (heading) heading.textContent = `Search results for “${query}”`;
      document.title = document.title.replace('Search results', `Search results for “${query}”`);
    }

    container.innerHTML = `
      <form class="search-page-form" role="search" action="${RESULTS_PAGE}" method="get">
        <input class="ais-SearchBox-input" type="search" name="q"
          autocomplete="off" spellcheck="false" maxlength="512">
        <button type="submit" class="search-page-submit">Search</button>
      </form>
      <p class="search-page-summary" aria-live="polite"></p>
      <div class="search-page-results"></div>`;

    const input = container.querySelector('input');
    const status = container.querySelector('.search-page-summary');
    const resultsContainer = container.querySelector('.search-page-results');

    input.value = query;
    input.placeholder = ALGOLIA_CONFIG.placeholder;
    input.setAttribute('aria-label', SEARCH_LABEL);

    if (!query) {
      status.textContent = 'Type a search term to see results.';
      input.focus();
      return;
    }

    status.textContent = 'Searching…';

    try {
      const { results, total } = await searchDocs(query);
      const perPage = ALGOLIA_CONFIG.resultsPerPage;
      const pageCount = Math.ceil(total / perPage);

      const currentPage = Math.min(page, Math.max(pageCount - 1, 0));
      if (currentPage !== page) {
        window.history.replaceState(null, '', resultsPageUrl(query, currentPage));
      }
      const pageResults = results.slice(currentPage * perPage, (currentPage + 1) * perPage);

      status.textContent = `${plural(total)} for “${query}” in ${ALGOLIA_CONFIG.scopeLabel}`;

      if (!pageResults.length) {
        resultsContainer.classList.add('no-results');
        return;
      }
      resultsContainer.append(renderHitList(pageResults), renderPagination(query, currentPage, pageCount));
    } catch (error) {
      status.textContent = 'Search is not available right now. Please try again later.';
      console.error(error);
    }
  }

  initHeaderSearch();
  initResultsPage();
})();
