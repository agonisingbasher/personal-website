export type Song={id:string;title:string;votes:number;simulatedVotes:number};
export type Show={id:string;artist:string;city:string;date:string;status:'confirmed'|'soon';genre:string;votingStatus:'open'|'paused'|'closed';maxVotesPerUser:number;allowVoteChange:boolean;checkinEnabled:boolean;checkinVisibility:'anonymous'|'public';checkinRetentionDays:number;checkinCooldownSeconds:number;songs?:Song[]};
export type Stats={shows:Show[];vibes:{vibe:string;count:number}[];realVotes:number;simulatedVotes:number};
export type Activity={id:number;eventId:string;type:string;source:string;payload:Record<string,unknown>;createdAt:string};
export async function getAPI<T>(path:string):Promise<T>{const base=process.env.API_URL||'http://localhost:8080';const res=await fetch(`${base}${path}`,{cache:'no-store',signal:AbortSignal.timeout(5000)});if(!res.ok)throw new Error(`API ${res.status}`);return res.json()}
