import { useMutation, useQueryClient } from "@tanstack/react-query"
import { format } from "date-fns"
import { type FormEvent, useState } from "react"
import { toast } from "sonner"

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { api } from "@/lib/api"
import { formatNumber } from "@/lib/format"

const SHOWN_TIME = "d MMM yyyy, HH:mm"

/** Deletes a site's events in a time window, such as a burst of spam. */
export function DeleteEvents({ siteId }: { siteId: string }) {
  const queryClient = useQueryClient()
  const [from, setFrom] = useState("")
  const [to, setTo] = useState("")
  const [path, setPath] = useState("")
  const [confirming, setConfirming] = useState(false)
  const [problem, setProblem] = useState("")

  const page = path.trim()
  const purge = useMutation({
    mutationFn: () =>
      api.purgeEvents(siteId, {
        from: new Date(from).toISOString(),
        to: new Date(to).toISOString(),
        path: page || undefined,
      }),
    onSuccess: ({ deleted }) => {
      void queryClient.invalidateQueries()
      toast.success(
        deleted === 1
          ? "Deleted 1 event"
          : `Deleted ${formatNumber(deleted)} events`
      )
    },
    onError: (err) => toast.error(err.message),
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    if (new Date(from) >= new Date(to)) {
      setProblem("The end must be after the start.")
      return
    }
    setProblem("")
    setConfirming(true)
  }

  return (
    <Card>
      <form onSubmit={submit} className="flex flex-col gap-6">
        <CardHeader>
          <CardTitle role="heading" aria-level={2}>
            Delete events
          </CardTitle>
          <CardDescription>
            Permanently deletes what was counted in a time window, such as a
            burst of spam. Times are in your time zone.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-2">
              <Label htmlFor="purge-from">From</Label>
              <Input
                id="purge-from"
                type="datetime-local"
                value={from}
                onChange={(e) => setFrom(e.target.value)}
                required
              />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="purge-to">Until</Label>
              <Input
                id="purge-to"
                type="datetime-local"
                value={to}
                onChange={(e) => setTo(e.target.value)}
                required
              />
            </div>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="purge-path">Only this page (optional)</Label>
            <Input
              id="purge-path"
              className="font-mono"
              placeholder="/wp-login.php"
              value={path}
              onChange={(e) => setPath(e.target.value)}
            />
          </div>
          {problem && (
            <p role="alert" className="text-sm text-destructive">
              {problem}
            </p>
          )}
        </CardContent>
        <CardFooter>
          <Button
            type="submit"
            variant="destructive"
            disabled={purge.isPending}
          >
            {purge.isPending ? "Deleting…" : "Delete events"}
          </Button>
        </CardFooter>
      </form>
      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete these events?</AlertDialogTitle>
            <AlertDialogDescription>
              {confirming &&
                `Every page view and event ${page ? `on ${page} ` : ""}from ${format(new Date(from), SHOWN_TIME)} until ${format(new Date(to), SHOWN_TIME)} will be deleted. This cannot be undone.`}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() => purge.mutate()}
            >
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  )
}
