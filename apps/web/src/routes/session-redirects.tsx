import { useQueryClient } from "@tanstack/react-query"
import { useEffect, useState } from "react"
import { Navigate, useLocation, useNavigate } from "react-router"

import type { AuthConfig } from "@/lib/api"
import {
  forgetReturnPath,
  rememberReturnPath,
  returnPath,
} from "@/lib/return-path"

/** Sends a visitor without a session to the home page, and back here once signed in. */
export function ToSignIn() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { pathname, search, hash } = useLocation()

  useEffect(() => {
    rememberReturnPath(pathname + search + hash)
    // What the cache knows is from before the session ended. The home page would believe it and
    // send the visitor straight back here.
    queryClient.setQueryData<AuthConfig>(["auth-config"], (config) =>
      config ? { ...config, signed_in: false } : undefined
    )
    queryClient.removeQueries({ queryKey: ["me"] })
    // Keep ?auth_error=… from a failed OAuth callback so the home page can show it.
    navigate(`/${search}`, { replace: true })
  }, [queryClient, navigate, pathname, search, hash])

  return null
}

/** Sends a signed-in visitor to the page they asked for, or to their sites. */
export function ToDashboard() {
  const [path] = useState(returnPath)
  useEffect(forgetReturnPath, [])
  return <Navigate to={path} replace />
}
