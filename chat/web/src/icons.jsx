// Tiny inline SVG icon set (stroke icons, currentColor) so we need no icon font or library.
const I = (d, extra = {}) => ({ size = 20 } = {}) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"
    stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" {...extra}>{d}</svg>
);

export const Menu = I(<><path d="M4 6h16M4 12h16M4 18h10" /></>);
export const Plus = I(<><path d="M12 5v14M5 12h14" /></>);
export const Paperclip = I(<path d="m21 11.5-8.6 8.6a5.5 5.5 0 0 1-7.8-7.8l8.6-8.6a3.7 3.7 0 0 1 5.2 5.2l-8.6 8.6a1.8 1.8 0 0 1-2.6-2.6l7.9-7.9" />);
export const Globe = I(<><circle cx="12" cy="12" r="9" /><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18" /></>);
export const ArrowUp = I(<path d="M12 19V5M5 12l7-7 7 7" />);
export const Stop = I(<rect x="6" y="6" width="12" height="12" rx="2" fill="currentColor" />);
export const Down = I(<path d="M12 5v14M5 12l7 7 7-7" />);
export const More = I(<><circle cx="5" cy="12" r="1.2" fill="currentColor" /><circle cx="12" cy="12" r="1.2" fill="currentColor" /><circle cx="19" cy="12" r="1.2" fill="currentColor" /></>);
export const Trash = I(<path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3" />);
export const Copy = I(<><rect x="9" y="9" width="11" height="11" rx="2" /><path d="M5 15V6a2 2 0 0 1 2-2h9" /></>);
export const Check = I(<path d="m5 12 5 5 9-10" />);
export const Close = I(<path d="M6 6l12 12M18 6 6 18" />);
export const Chevron = I(<path d="m9 6 6 6-6 6" />);
export const Edit = I(<path d="M4 20h4L19 9a2.8 2.8 0 0 0-4-4L4 16v4z" />);
export const Users = I(<><circle cx="9" cy="8" r="3.5" /><path d="M2.5 20a6.5 6.5 0 0 1 13 0M16 4.5a3.5 3.5 0 0 1 0 7M18 14a6 6 0 0 1 3.5 6" /></>);
export const Logout = I(<path d="M10 4H5v16h5M15 8l4 4-4 4M19 12H9" />);
export const Sparkle = I(<path d="M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8L12 3zM19 16l.8 2.2L22 19l-2.2.8L19 22l-.8-2.2L16 19l2.2-.8L19 16z" />);
