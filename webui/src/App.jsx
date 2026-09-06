import { useEffect, useState, useCallback } from 'react'

const API_BASE = 'http://127.0.0.1:8080'
const POLL_INTERVAL_MS = 4000

// Used only when the controller API is unreachable, so the dashboard is
// still inspectable/demo-able without the Go binary running.
const DEMO_DATA = {
  services: [
    { name: 'DHCP', healthy: true, detail: 'listening :67 · 3 leases' },
    { name: 'TFTP', healthy: true, detail: 'listening :69 · read-only' },
    { name: 'DNS', healthy: true, detail: '2 records · zone: recovery.local' },
    { name: 'YubiKey', healthy: false, detail: 'no device present' },
  ],
  leases: [
    { mac: 'aa:bb:cc:00:01:07', ip: '10.0.0.107', hostname: 'wh-a-07', pxe: true },
    { mac: 'aa:bb:cc:00:01:11', ip: '10.0.0.111', hostname: 'wh-a-11', pxe: true },
    { mac: 'aa:bb:cc:00:01:12', ip: '10.0.0.112', hostname: 'wh-a-12', pxe: false },
  ],
  timestamp: new Date().toISOString(),
}

function useClock() {
  const [now, setNow] = useState(new Date())
  useEffect(() => {
    const id = setInterval(() => setNow(new Date()), 1000)
    return () => clearInterval(id)
  }, [])
  return now
}

function StatusLed({ healthy }) {
  return <span className={`led ${healthy ? 'ok' : 'fail'}`} />
}

function ServiceBay({ name, healthy, detail }) {
  return (
    <div className="bay">
      <div className="bay-label">{name}</div>
      <div className="bay-status-row">
        <StatusLed healthy={healthy} />
        <span className={`bay-status-text ${healthy ? 'ok' : 'fail'}`}>
          {healthy ? 'ONLINE' : 'OFFLINE'}
        </span>
      </div>
      <div className="bay-detail">{detail}</div>
    </div>
  )
}

export default function App() {
  const [status, setStatus] = useState(null)
  const [isLive, setIsLive] = useState(true)
  const now = useClock()

  const poll = useCallback(async () => {
    try {
      const res = await fetch(`${API_BASE}/api/status`, { cache: 'no-store' })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const data = await res.json()
      setStatus(data)
      setIsLive(true)
    } catch (e) {
      setStatus(DEMO_DATA)
      setIsLive(false)
    }
  }, [])

  useEffect(() => {
    poll()
    const id = setInterval(poll, POLL_INTERVAL_MS)
    return () => clearInterval(id)
  }, [poll])

  if (!status) return null

  return (
    <div className="console">
      <header className="nameplate">
        <div>
          <div className="nameplate-title">
            ARM <span>//</span> RECOVERY CONSOLE
          </div>
          <div className="nameplate-sub">air-gapped network configuration &amp; recovery matrix — fallback dashboard</div>
        </div>
        <div className="clock">{now.toLocaleTimeString([], { hour12: false })}</div>
      </header>

      {!isLive && (
        <div className="offline-banner">
          ⚠ Controller API unreachable at {API_BASE} — showing demo data. Run{' '}
          <code>./bin/controller serve</code> to see live status. This is a read-only
          view; the TUI (<code>./bin/controller tui</code>) remains the primary
          interface and works with no browser at all.
        </div>
      )}

      <div className="section-header">
        <span className="label">Service Bays</span>
        <span className="rule" />
      </div>
      <div className="bay-grid">
        {status.services.map((s) => (
          <ServiceBay key={s.name} name={s.name} healthy={s.healthy} detail={s.detail} />
        ))}
      </div>

      <div className="section-header">
        <span className="label">DHCP Leases / PXE Clients</span>
        <span className="rule" />
      </div>

      {status.leases.length === 0 ? (
        <div className="empty-state">
          No leases yet — waiting for a target host to PXE boot on the recovery LAN.
        </div>
      ) : (
        <table className="lease-table">
          <thead>
            <tr>
              <th>MAC Address</th>
              <th>IP Address</th>
              <th>Hostname</th>
              <th>PXE</th>
            </tr>
          </thead>
          <tbody>
            {status.leases.map((l) => (
              <tr key={l.mac}>
                <td>{l.mac}</td>
                <td>{l.ip}</td>
                <td>{l.hostname}</td>
                <td>{l.pxe ? <span className="pxe-pill pulse">ACTIVE</span> : '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      <div className="footer-note">
        Read-only view. Destructive recovery actions (re-image / wipe / restore)
        are only available from the TUI and always require a YubiKey touch —
        this browser dashboard cannot trigger them.
      </div>
    </div>
  )
}
