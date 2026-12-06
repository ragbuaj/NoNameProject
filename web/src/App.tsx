import { PermissionsProvider } from '@/shell/permissions'
import { RouterProvider } from '@/shell/router'
import { Shell } from '@/shell/Shell'

// Layout, menu and screens live in src/shell (docs/shell-web.md).
export default function App() {
  return (
    <RouterProvider>
      <PermissionsProvider>
        <Shell />
      </PermissionsProvider>
    </RouterProvider>
  )
}
