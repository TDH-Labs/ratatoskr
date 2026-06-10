'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { navItems } from './navItems';

/**
 * Bottom tab bar for small screens (app-like navigation). Hidden on md+ where
 * the Sidebar takes over. Honors the bottom safe-area inset on notched phones.
 */
export default function MobileNav() {
  const pathname = usePathname();

  return (
    <nav
      className="md:hidden fixed bottom-0 inset-x-0 z-40 bg-white border-t border-slate-200 pb-[env(safe-area-inset-bottom)]"
      aria-label="Primary"
    >
      <ul className="flex justify-around">
        {navItems.map((item) => {
          const isActive = pathname === item.path;
          return (
            <li key={item.path} className="flex-1">
              <Link
                href={item.path}
                aria-current={isActive ? 'page' : undefined}
                className={`flex flex-col items-center justify-center gap-1 py-2 text-[11px] transition-colors ${
                  isActive ? 'text-emerald-600' : 'text-slate-400 hover:text-slate-600'
                }`}
              >
                <span className={isActive ? 'text-emerald-500' : 'text-slate-400'}>
                  {item.icon}
                </span>
                <span className="leading-none">{item.name}</span>
              </Link>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
