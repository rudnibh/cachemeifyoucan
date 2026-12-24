import {useSyncExternalStore} from 'react';

const light = {
  blue: '#a6bfd8', green: '#a9c9b4', violet: '#bcaad6', amber: '#dec09b',
  red: '#d7a1ae', neutral: '#c6c5cd', text: '#34363f', muted: '#696b76',
  border: '#e3e3df', panel: '#ffffff', edge: '#aaa4b5', mask: '#fafaf8bb',
};
const dark = {...light, text: '#efedf4', muted: '#b9b5c4', border: '#45434f',
  panel: '#2c2c34', edge: '#8d879c', mask: '#24242bbb', neutral: '#827e91'};

function subscribe(notify: () => void) {
  const observer = new MutationObserver(notify);
  observer.observe(document.documentElement, {attributes: true, attributeFilter: ['data-theme']});
  return () => observer.disconnect();
}

export function usePalette() {
  const isDark = useSyncExternalStore(subscribe, () => document.documentElement.dataset.theme === 'dark');
  return isDark ? dark : light;
}

// ECharts renders on canvas, so resolve semantic colors before passing options.
// Preserve formatter callbacks and non-plain objects such as gradients.
export function resolveColors<T>(value: T, palette: typeof light): T {
  if (typeof value === 'string' && value.startsWith('theme:')) {
    return (palette[value.slice(6) as keyof typeof light] ?? value) as T;
  }
  if (Array.isArray(value)) return value.map(item => resolveColors(item, palette)) as T;
  if (value && typeof value === 'object' && Object.getPrototypeOf(value) === Object.prototype) {
    return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, resolveColors(item, palette)])) as T;
  }
  return value;
}
