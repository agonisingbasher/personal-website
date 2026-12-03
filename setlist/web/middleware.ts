import createMiddleware from 'next-intl/middleware';
import {NextRequest,NextResponse} from 'next/server';
const intl=createMiddleware({locales:['pt','en','es','fr'],defaultLocale:'pt',localePrefix:'always'});
export default function middleware(request:NextRequest){
 const parts=request.nextUrl.pathname.split('/').filter(Boolean);const locale=['pt','en','es','fr'].includes(parts[0])?parts[0]:'pt';
 if(parts.some((part,index)=>index>0&&(part==='profile'||part==='admin'))&&!request.cookies.has('setlist_session'))return NextResponse.redirect(new URL(`/${locale}/login`,request.url));
 return intl(request);
}
export const config={matcher:['/((?!api|_next|.*\\..*).*)']};
