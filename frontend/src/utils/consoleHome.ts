export function consoleHomePath(auth: {
  isEmployee: boolean
  hasValidTenant: boolean
  hasRole: (min: 'employee' | 'viewer' | 'contributor' | 'admin' | 'owner') => boolean
}): string {
  if (!auth.hasValidTenant) return '/onboarding/workspace'
  if (auth.isEmployee) return '/employee'
  if (auth.hasRole('admin')) return '/platform/overview'
  return '/platform/knowledge-bases'
}
