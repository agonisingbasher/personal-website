import {getRequestConfig} from 'next-intl/server';
export default getRequestConfig(async ({requestLocale})=>{const locale=await requestLocale;const lang=['pt','en','es','fr'].includes(locale||'')?locale!:'pt';return {locale:lang,messages:(await import(`../messages/${lang}.json`)).default};});
