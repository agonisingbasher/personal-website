import AuthPanel from '@/components/AuthPanel';
export default async function Page({params,searchParams}:{params:Promise<{locale:string}>;searchParams:Promise<{token?:string}>}){const [{locale},{token}]=await Promise.all([params,searchParams]);return <AuthPanel mode="confirm-email" locale={locale} token={token}/>}
