import React, { createContext, useContext, useEffect, useState } from 'react';

type ThemeMode = 'dark' | 'light';

interface ThemeCtx {
  mode: ThemeMode;
  toggle: () => void;
}

const ThemeContext = createContext<ThemeCtx>({ mode: 'dark', toggle: () => {} });

export const ThemeProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [mode, setMode] = useState<ThemeMode>(() => {
    try {
      const saved = localStorage.getItem('pf_console_theme');
      if (saved === 'light' || saved === 'dark') return saved;
    } catch {
      // Sandboxed iframes may restrict localStorage access; default to light mode.
    }
    return 'light';
  });

  useEffect(() => {
    const root = document.documentElement;
    if (mode === 'dark') {
      root.classList.add('dark');
    } else {
      root.classList.remove('dark');
    }
    try {
      localStorage.setItem('pf_console_theme', mode);
    } catch {
      // Ignore storage write errors in restricted iframe contexts.
    }
  }, [mode]);

  const toggle = () => setMode((prev) => (prev === 'dark' ? 'light' : 'dark'));

  return <ThemeContext.Provider value={{ mode, toggle }}>{children}</ThemeContext.Provider>;
};

export const useTheme = () => useContext(ThemeContext);
