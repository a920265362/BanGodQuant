#!/usr/bin/env python3
"""V9.0-A research backtester. No live orders. UTC 4h OHLC, aggregate 12h/1D.
Requires pandas, numpy, requests. Default test 2021-12-03 through 2026-12-02 inclusive.
Online: python banmuxia_v9a_backtest.py
Offline: python banmuxia_v9a_backtest.py --csv BTCUSDT_4h.csv
Funding/liquidation, exchange rounding and intrabar equity paths not modeled.
"""
import argparse, time, json
from pathlib import Path
from collections import defaultdict
import numpy as np
import pandas as pd
import requests
STEP=pd.Timedelta(hours=4)

def load(path):
    df = pd.read_csv(path)
    df.columns = df.columns.str.strip().str.lower()
    t = next(c for c in ('timestamp','date','time','open_time','datetime','ts') if c in df)
    if pd.api.types.is_numeric_dtype(df[t]):
        ts = pd.to_datetime(df[t], unit='ms' if abs(df[t].iloc[0]) > 1e11 else 's', utc=True)
    else:
        ts = pd.to_datetime(df[t], utc=True)
    df['ts'] = ts
    df = df[['ts','open','high','low','close']].sort_values('ts').reset_index(drop=True)
    for c in ['open','high','low','close']:
        df[c] = pd.to_numeric(df[c], errors='raise')
    if len(df)<3 or df.ts.duplicated().any() or not np.isfinite(df.iloc[:,1:].to_numpy()).all():
        raise ValueError('Missing/duplicate/invalid OHLC data')
    if ((df.low<=0)|(df.high<df[['open','close','low']].max(axis=1))|(df.low>df[['open','close']].min(axis=1))).any():
        raise ValueError('Invalid OHLC bounds')
    return df


def hist(df):
    c=df.close
    dif=c.ewm(span=12,adjust=False).mean()-c.ewm(span=26,adjust=False).mean()
    return (2*(dif-dif.ewm(span=9,adjust=False).mean())).to_numpy()


def signals(df,near=.1,noise=.2,scale_window=60,lookback=180,warmup=100):
    h=hist(df); lo=df.low.to_numpy(); hi=df.high.to_numpy(); out=[]
    for side in (1,-1):
        x=-side*h; legs=[]; active=None; last=None
        for t in range(1,len(df)):
            v,prev=x[t],x[t-1]
            if active is not None and prev>0 and v>prev and prev<=near*active['peak'] and t-1>active['start']:
                legs.append(active); active=None; last=None
            if active is None and v>0:
                active=dict(start=t,peak=v,p=lo[t] if side==1 else hi[t],scale=np.abs(h[max(0,t-scale_window):t+1]).max())
            if active is None: continue
            active['peak']=max(active['peak'],v)
            active['p']=min(active['p'],lo[t]) if side==1 else max(active['p'],hi[t])
            if t>=max(warmup,2) and v<prev and prev>=x[t-2] and prev>0:
                p,pk=active['p'],active['peak']
                prior=[z for z in legs if z['peak']>=noise*z['scale'] and t-z['start']<=lookback][-2:]
                if len(prior)==2 and prior[0]['peak']>prior[1]['peak']>pk and side*prior[0]['p']>side*prior[1]['p']>side*p and (last is None or side*p<side*last):
                    out.append(dict(i=t,ts=df.ts.iloc[t],side=side,stop=p,peak1=prior[0]['peak'],peak2=prior[1]['peak'],peak3=pk,price1=prior[0]['p'],price2=prior[1]['p']))
                    last=p
            if v<=0:
                legs.append(active); active=None; last=None
    return pd.DataFrame(sorted(out,key=lambda s:s['i']),columns=['i','ts','side','stop','peak1','peak2','peak3','price1','price2'])



def fetch(start,end):
    rows=[]; cursor=int(end.timestamp()*1000)-1; lo=int(start.timestamp()*1000)
    session=requests.Session()
    while cursor>=lo:
        for attempt in range(5):
            try:
                r=session.get('https://api.bybit.com/v5/market/kline',params=dict(category='linear',symbol='BTCUSDT',interval='240',limit=1000,end=cursor),timeout=30)
                r.raise_for_status(); j=r.json()
                if j['retCode']!=0: raise RuntimeError(j['retMsg'])
                batch=j['result']['list']; break
            except (requests.RequestException,ValueError,KeyError,RuntimeError):
                if attempt==4: raise
                time.sleep(2**attempt)
        if not batch: raise RuntimeError('Incomplete history: empty page')
        rows.extend([b[:5] for b in batch]); nxt=min(int(b[0]) for b in batch)-1
        if nxt>=cursor: raise RuntimeError('Pagination did not advance')
        cursor=nxt; time.sleep(.12)
    df=pd.DataFrame(rows,columns=['ts','open','high','low','close']); df.ts=pd.to_datetime(pd.to_numeric(df.ts),unit='ms',utc=True)
    for k in ['open','high','low','close']: df[k]=pd.to_numeric(df[k])
    return df.sort_values('ts').drop_duplicates('ts').reset_index(drop=True)

def validate(df,start,end):
    df=df[(df.ts>=start)&(df.ts<end)].reset_index(drop=True)
    expected=pd.date_range(start,end,freq='4h',inclusive='left')
    if not pd.DatetimeIndex(df.ts).equals(expected):
        missing=expected.difference(pd.DatetimeIndex(df.ts)); raise ValueError(f'Incomplete 4h history: {len(missing)} missing; first: {list(missing[:5])}')
    if not np.isfinite(df[['open','high','low','close']]).all().all() or ((df.low<=0)|(df.high<df[['open','close','low']].max(axis=1))|(df.low>df[['open','close']].min(axis=1))).any(): raise ValueError('Invalid OHLC')
    return df

def aggregate(df,hours):
    r=df.set_index('ts').resample(f'{hours}h',origin='epoch',label='left',closed='left')
    z=r.agg({'open':'first','high':'max','low':'min','close':'last'});return z[r.close.count()==hours//4].reset_index()

def candidates(df,tf,hours,start,div=True):
    h=hist(df); c=df.close.to_numpy(); L=df.low.to_numpy(); H=df.high.to_numpy(); ts=df.ts.tolist()
    ma=np.stack([df.close.rolling(n).mean().to_numpy() for n in (30,90,120)])
    lo=np.min(ma,axis=0); hi=np.max(ma,axis=0); width=(hi-lo)/((hi+lo)/2)
    sg=[]
    if div:
        sg += [dict(i=int(z.i),s=int(z.side),stop=float(z.stop),k='div') for z in signals(df).itertuples()]
    setup=None; armed=-999
    for i in range(120,len(df)):
        if setup is not None:
            j,s=setup
            if i-j>10 or (c[i]<lo[i] if s==1 else c[i]>hi[i]): setup=None
            elif i>j and (L[i]<=hi[i]*1.005 and c[i]>hi[i] if s==1 else H[i]>=lo[i]*.995 and c[i]<lo[i]):
                sg.append(dict(i=i,s=s,stop=min(L[i],lo[i])*.999 if s==1 else max(H[i],hi[i])*1.001,k='ma'));setup=None;armed=-999;continue
        if setup is None and width[i-1]<=.03: armed=i-1
        if setup is None and i-armed<=5:
            s=1 if c[i]>hi[i]*1.01 and c[i-1]<=hi[i-1]*1.01 else -1 if c[i]<lo[i]*.99 and c[i-1]>=lo[i-1]*.99 else 0
            if s: setup=(i,s);armed=-999
    out=[]
    for z in sg:
        i=z['i']; e=i+1; s=z['s']; k=z['k']
        if ts[i]<start or e>=len(df):continue
        ex=None
        for j in range(e,len(df)):
            if (k=='div' and j==e and s*(h[j]-h[j-1])<=0) or j-e+1>=(30 if k=='div' else 60) or (k=='ma' and s*(c[j]-ma[0,j])<0):
                ex=ts[j]+pd.Timedelta(hours=hours);break
        out.append(dict(tf=tf,t=ts[e],s=s,stop=z['stop'],k=k,ex=ex))
    return out

def simulate(df,start,risk=.025,cap=.05,fee=.0005,slip=.0003):
    sg=candidates(aggregate(df,24),'1D',24,start)+candidates(aggregate(df,12),'12h',12,start)+candidates(df,'4h',4,start,False)
    rank={'1D':0,'12h':1,'4h':2};sg.sort(key=lambda z:(z['t'],rank[z['tf']],z['k']!='ma'))
    by=defaultdict(list)
    for z in sg:by[z['t']].append(z)
    b=10000.;ps=[];tr=[];curve=[];maxlev=0.
    def mtm(price):return b+sum(p['s']*(price-p['e'])*p['q']-price*p['q']*fee for p in ps)
    def close(p,raw,t,reason):
        nonlocal b
        px=raw*(1-p['s']*slip);q=p['q'];e=p['e'];s=p['s'];pnl=s*(px-e)*q-(e+px)*q*fee
        b+=s*(px-e)*q-px*q*fee;tr.append(dict(tf=p['tf'],model=p['k'],entry_time=p['t'],exit_time=t,side=s,entry=e,exit=px,qty=q,stop=p['stop'],reason=reason,pnl=pnl));ps.remove(p)
    for r in df.itertuples():
        if r.ts<start:continue
        for p in ps[:]:
            if p['s']*(r.open-p['stop'])<=0:close(p,r.open,r.ts,'gap_stop')
            elif p['ex'] is not None and r.ts>=p['ex']:close(p,r.open,r.ts,'rule')
        for z in by[r.ts]:
            s=z['s'];stop=z['stop']
            if any(p['tf']==z['tf'] or p['s']!=s for p in ps):continue
            eq=mtm(r.open);e=r.open*(1+s*slip);es=stop*(1-s*slip);u=s*(e-es)+fee*(e+es)
            if eq<=0 or s*(e-stop)<=0 or u<=0:continue
            er=sum(max(0,p['s']*(r.open-p['stop']*(1-p['s']*slip))*p['q']+(p['stop']*(1-p['s']*slip)-r.open)*p['q']*fee) for p in ps)
            available=min(eq*risk,max(0,eq*cap-er));room=max(0,3*eq-sum(p['q']*r.open for p in ps));q=min(available/u,room/e)
            if q<=0 or available<eq*risk*.1:continue
            ps.append(dict(z,e=e,q=q));b-=q*e*fee;maxlev=max(maxlev,sum(p['q']*r.open for p in ps)/mtm(r.open))
        for p in ps[:]:
            if (r.low<=p['stop'] if p['s']==1 else r.high>=p['stop']):close(p,p['stop'],r.ts,'stop')
            elif r.ts==df.ts.iloc[-1]:close(p,r.close,r.ts+STEP,'end')
        curve.append(dict(ts=r.ts,equity=mtm(r.close)))
    trades=pd.DataFrame(tr,columns=['tf','model','entry_time','exit_time','side','entry','exit','qty','stop','reason','pnl']);eq=pd.DataFrame(curve);w=trades.pnl>0;loss=-trades.loc[~w,'pnl'].sum();peak=eq.equity.cummax().clip(lower=10000)
    summary=dict(final=float(eq.equity.iloc[-1]),ret=float(eq.equity.iloc[-1]/10000-1),dd=float((1-eq.equity/peak).max()),trades=len(trades),win=float(w.mean()) if len(trades) else None,pf=float(trades.loc[w,'pnl'].sum()/loss) if loss else None,max_entry_leverage=float(maxlev))
    return summary,trades,eq,pd.DataFrame(sg)

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument('--csv');p.add_argument('--start',default='2021-12-03');p.add_argument('--end',default='2026-12-02');p.add_argument('--warmup-days',type=int,default=300);p.add_argument('--out',default='v9a_results');args=p.parse_args()
    start=pd.Timestamp(args.start,tz='UTC');end=pd.Timestamp(args.end,tz='UTC')+pd.Timedelta(days=1);warm=start-pd.Timedelta(days=args.warmup_days)
    if args.warmup_days<230 or end<=start: p.error('Need >=230 days warmup and valid date range')
    out=Path(args.out);out.mkdir(parents=True,exist_ok=True)
    df=validate(load(args.csv) if args.csv else fetch(warm,end),warm,end);df.to_csv(out/'BTCUSDT_4h.csv',index=False)
    results={}
    for name,risk,cap,fee,slip in [('balanced',.01,.02,.0005,.0003),('aggressive',.025,.05,.0005,.0003),('aggressive_double_cost',.025,.05,.001,.0006)]:
        summary,tr,eq,sg=simulate(df,start,risk,cap,fee,slip);results[name]=summary
        for label,z in [('trades',tr),('equity',eq),('signals',sg)]:z.to_csv(out/f'{name}_{label}.csv',index=False)
    (out/'summary.json').write_text(json.dumps(results,indent=2),encoding='utf-8');print(json.dumps(results,indent=2))
if __name__=='__main__':main()
