import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Plus } from "lucide-react"
import { type FormEvent, useState } from "react"
import { useNavigate, useSearchParams } from "react-router"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { api } from "@/lib/api"

/** The add-site button and form. `?add=1` in the URL opens it (from the sidebar). */
export function AddSiteDialog({ fromUrl = false }: { fromUrl?: boolean }) {
  const [params, setParams] = useSearchParams()
  const [opened, setOpened] = useState(false)
  const open = opened || (fromUrl && params.get("add") === "1")
  const setOpen = (o: boolean) => {
    setOpened(o)
    if (!o && fromUrl && params.has("add"))
      setParams((p) => {
        const q = new URLSearchParams(p)
        q.delete("add")
        return q
      })
  }
  const [name, setName] = useState("")
  const [domain, setDomain] = useState("")
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  const create = useMutation({
    mutationFn: api.createSite,
    onSuccess: async (site) => {
      await queryClient.invalidateQueries({ queryKey: ["sites"] })
      setOpen(false)
      navigate(`/sites/${site.id}?new=1`)
    },
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate({ name, domain })
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        setOpen(o)
        if (!o) create.reset()
      }}
    >
      <DialogTrigger asChild>
        <Button>
          <Plus />
          Add site
        </Button>
      </DialogTrigger>
      <DialogContent>
        <form onSubmit={submit} className="flex flex-col gap-4">
          <DialogHeader>
            <DialogTitle>Add a website</DialogTitle>
            <DialogDescription>
              Subdomains of the domain are tracked too.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-2">
            <Label htmlFor="domain">Domain</Label>
            <Input
              id="domain"
              placeholder="example.com"
              value={domain}
              onChange={(e) => setDomain(e.target.value)}
              required
              autoFocus
            />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="name">Name (optional)</Label>
            <Input
              id="name"
              placeholder="My blog"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          {create.isError && (
            <p role="alert" className="text-sm text-destructive">
              {create.error.message}
            </p>
          )}
          <DialogFooter>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending ? "Adding…" : "Add site"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
