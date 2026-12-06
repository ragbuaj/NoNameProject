import { allows } from './permState'
import { usePermissions } from './permState'
import { routes, type AppRoute } from './routes'

export const isCurrent = (r: AppRoute, path: string) => path === r.path || (Boolean(r.prefix) && path.startsWith(r.path + '/'))

/**
 * Routes the user may see in the menu. Signed out: only the public ones.
 * While permissions load, entries that need one stay hidden rather than
 * flashing in and out.
 */
export function useVisibleRoutes(filter: (r: AppRoute) => boolean = () => true): AppRoute[] {
  const perms = usePermissions()
  return routes.filter((r) => filter(r) && allows(perms, r.access) === true)
}

