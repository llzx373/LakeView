import { createRoot } from 'react-dom/client';
import App from './App';
import { ThemeProvider } from './theme/ThemeProvider';
import './styles.css';
import './themes/helios/tokens.css';
import './themes/helios/theme.css';
import './components/PipelineTopology.css';
import './components/PipelineExplorer.css';
import './components/AnomalyLens.css';
import './components/RuntimeInventory.css';
import './components/federation/Federation.css';

createRoot(document.getElementById('root')!).render(<ThemeProvider><App /></ThemeProvider>);
