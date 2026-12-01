import { createRoot } from 'react-dom/client'
import Kid from './Kid'
import Admin from './Admin'

createRoot(document.getElementById('root')!).render(
  location.pathname.startsWith('/admin') ? <Admin /> : <Kid />,
)
