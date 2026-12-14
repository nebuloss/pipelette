import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import App from './ui/app'
import './ui/styles/index.css'

// A lazy chunk of a build replaced since this tab loaded (the terminal's)
// is gone: load the new build rather than show a broken page.
window.addEventListener('vite:preloadError', () => window.location.reload())

const root = document.getElementById('root')
if (root === null) {
  throw new Error('pipelette: #root is missing from index.html')
}

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
