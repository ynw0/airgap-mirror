import { useEffect, useState } from 'react'
import { app } from '../backend'
import { errorText } from '../format'

export function ArchiveSettings({server = false}: {server?: boolean}) {
  const [months,setMonths] = useState(12)
  const [directory,setDirectory] = useState('')
  const [message,setMessage] = useState('')
  useEffect(() => {
    let active = true
    app().GetArchiveSettings(server).then(s => { if(active){setMonths(s.months);setDirectory(s.directory)} })
      .catch(e => {if(active)setMessage(errorText(e))})
    return () => { active=false }
  },[server])
  async function save() {
    try { await app().SetArchiveMonths(server,months);setMessage('归档周期已保存。') }
    catch(e){setMessage(errorText(e))}
  }
  return <section className="card"><h3>{server?'服务器':'本机'}日志归档</h3>
    <div className="button-row"><label>归档周期（月）<input type="number" min={1} max={120} value={months} onChange={e=>setMonths(Number(e.target.value))}/></label>
    <button disabled={!directory || !Number.isInteger(months) || months<1 || months>120} onClick={save}>保存周期</button></div>
    <small>{directory}</small>{message && <p role="status">{message}</p>}
  </section>
}
