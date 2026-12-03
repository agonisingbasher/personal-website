import createMiddleware from 'next-intl/middleware';
export default createMiddleware({locales:['pt','en','es','fr'],defaultLocale:'pt',localePrefix:'always'});
export const config={matcher:['/((?!api|_next|.*\\..*).*)']};
