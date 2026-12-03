import {NextIntlClientProvider,hasLocale} from 'next-intl';
import {getMessages} from 'next-intl/server';
import {notFound} from 'next/navigation';
import Link from 'next/link';
type Props={children:React.ReactNode;params:Promise<{locale:string}>};
export async function generateMetadata({params}:Props){const {locale}=await params;return {title:'SETLIST — Hub de turnês',description:locale==='pt'?'Vote no setlist de shows fictícios em tempo real.':'Vote for fictional concert setlists in real time.'}}
export default async function LocaleLayout({children,params}:Props){
 const {locale}=await params;if(!hasLocale(['pt','en','es','fr'],locale))notFound();
 const m=await getMessages();const t=m as Record<string,string>;
 const portfolio='https://agonisingbasher.github.io/personal-website/?lang=pt-BR';
 const info=`https://agonisingbasher.github.io/personal-website/setlist/`;
 const back={pt:'Voltar ao portfólio',en:'Back to portfolio',es:'Volver al portafolio',fr:'Retour au portfolio'}[locale];
 return <html lang={locale}><body><NextIntlClientProvider messages={m}><div id="inicio">
  <header className="border-b border-white/10"><div className="shell flex min-h-20 flex-wrap items-center justify-between gap-4 py-4"><Link href={`/${locale}`} className="flex items-center gap-2 font-black tracking-wider"><img src="/icon.png" alt="" width="34" height="34" className="rounded-lg"/>A. AGONISINGBASHER <span className="text-amber">/ SETLIST</span></Link><nav className="flex flex-wrap items-center gap-5 text-sm"><Link href={`/${locale}`}>{t.navProjects}</Link><a href={`${info}site-development.html?lang=${locale}`}>{t.navAbout}</a><Link href={`/${locale}/stats`}>{t.navStats}</Link><Link href={`/${locale}/login`} className="text-amber">{t.navLogin}</Link><Link href={`/${locale}/profile`}>{t.navAccount}</Link><a className="rounded border border-amber px-3 py-2 text-amber" href={`${portfolio}#projetos`}>{back}</a></nav><div className="flex gap-2" aria-label={t.language}>{['pt','en','es','fr'].map(l=><Link key={l} href={`/${l}`} className={`rounded border px-2 py-1 text-xs font-bold ${l===locale?'border-amber text-amber':'border-white/20'}`}>{l.toUpperCase()}</Link>)}</div></div></header>
  <main>{children}</main><footer className="mt-24 border-t border-white/10"><div className="shell flex flex-wrap items-center gap-5 py-8 text-xs"><a href={`${portfolio}#inicio`} className="font-bold">A. AGONISINGBASHER</a><span className="muted">{t.madeBy}</span><span>02/12/2026</span><a href={`${info}support.html?lang=${locale}`}>{t.support}</a><a href={`${info}site-development.html?lang=${locale}`}>{t.aboutSite}</a><a href="#inicio">{t.top}</a></div></footer></div></NextIntlClientProvider></body></html>
}
