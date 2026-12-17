import { ScrollRestoration, type Location } from 'react-router-dom';

const byPath = (location: Location) => location.pathname;

/** Keyed by path, so table state written to the query string keeps the scroll position. */
export const PageScroll = () => <ScrollRestoration getKey={byPath} />;
