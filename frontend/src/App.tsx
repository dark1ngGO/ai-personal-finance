import Alert from '@mui/material/Alert'
import Container from '@mui/material/Container'
import CssBaseline from '@mui/material/CssBaseline'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useEffect, useState } from 'react'
import { version } from '../package.json'
import { fetchBackendVersion } from './api/health'

type HealthState =
  { status: 'loading' } | { status: 'ready'; version: string } | { status: 'error' }

export default function App() {
  const [health, setHealth] = useState<HealthState>({ status: 'loading' })

  useEffect(() => {
    const controller = new AbortController()
    void fetchBackendVersion(controller.signal).then(
      (version) => {
        if (!controller.signal.aborted) setHealth({ status: 'ready', version })
      },
      () => {
        if (!controller.signal.aborted) setHealth({ status: 'error' })
      },
    )
    return () => controller.abort()
  }, [])

  return (
    <>
      <CssBaseline />
      <Container component="main" maxWidth="sm" sx={{ py: 8 }}>
        <Stack spacing={2}>
          <Typography component="h1" variant="h4">
            Personal Finance Manager
          </Typography>
          <Typography color="text.secondary">Версия интерфейса {version}</Typography>
          {health.status === 'loading' && (
            <Alert severity="info" role="status">
              Проверяем доступность сервера…
            </Alert>
          )}
          {health.status === 'ready' && (
            <Alert severity="success" role="status">
              Сервер готов. Версия {health.version}
            </Alert>
          )}
          {health.status === 'error' && (
            <Alert severity="error">
              Сервер недоступен. Обновите страницу для повторной проверки.
            </Alert>
          )}
        </Stack>
      </Container>
    </>
  )
}
