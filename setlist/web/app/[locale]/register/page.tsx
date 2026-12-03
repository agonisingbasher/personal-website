import AuthPanel from '@/components/AuthPanel';
export default async function Page({params}:{params:Promise<{locale:string}>}){const {locale}=await params;return <AuthPanel mode="register" locale={locale}/>}
