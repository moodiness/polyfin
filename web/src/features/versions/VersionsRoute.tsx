import { useMutation, useQuery } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { fetchVersionBlocks, queryClient, queryKeys, unblockVersion } from '@/api'
import { PageLayout } from '@/app/PageLayout'
import { errorMessage, formatBytes } from '@/format'
import { useI18n } from '@/i18n'
import {
  Block,
  Button,
  InlineError,
  RelativeTime,
  Row,
  RowList,
  SkeletonRows,
  useToast,
} from '@/ui'
import { userQuery, UserPicker, useVersionsUser } from './parts'
import TitleFinder from './TitleFinder'

/**
 * `/versions`: finds a movie or an episode, as a user sees it, to explain its versions, and lists
 * the files blocked for every title.
 */
export default function VersionsRoute() {
  const { t } = useI18n()
  const [user, setUser] = useVersionsUser()
  const navigate = useNavigate()
  return (
    <PageLayout title={t.versions.title} lede={t.versions.description}>
      <Block title={t.versions.find}>
        <div className="flex flex-col gap-4">
          <UserPicker user={user} onUser={setUser} />
          <TitleFinder
            key={user}
            user={user}
            onPick={(title) => void navigate(`/versions/${title.id}${userQuery(user)}`)}
          />
        </div>
      </Block>
      <BlockedEverywhere />
    </PageLayout>
  )
}

/** The files blocked for every title, each with Unblock. */
function BlockedEverywhere() {
  const { t, language } = useI18n()
  const text = t.versions
  const toast = useToast()
  const blocks = useQuery({
    queryKey: queryKeys.versionBlocks,
    queryFn: ({ signal }) => fetchVersionBlocks(signal),
  })
  const unblock = useMutation({
    mutationFn: unblockVersion,
    onSuccess: () => {
      toast(text.unblockDone, { tone: 'ok' })
      void queryClient.invalidateQueries({ queryKey: queryKeys.versionBlocks })
    },
    onError: (error) => toast(errorMessage(t, error), { tone: 'danger' }),
  })
  return (
    <Block title={text.everywhere} count={blocks.data?.length}>
      <p className="mb-3 max-w-measure text-small text-ink-2">{text.everywhereHelp}</p>
      {blocks.isPending ? (
        <SkeletonRows rows={2} />
      ) : blocks.isError ? (
        <InlineError onRetry={() => void blocks.refetch()} retrying={blocks.isFetching}>
          {errorMessage(t, blocks.error)}
        </InlineError>
      ) : blocks.data.length === 0 ? (
        <p className="text-small text-ink-2">{text.noBlocks}</p>
      ) : (
        <RowList compact aria-label={text.everywhere}>
          {blocks.data.map((block) => (
            <Row
              key={block.id}
              title={<span className="break-all">{block.name}</span>}
              meta={
                <span className="flex min-w-0 flex-col break-words">
                  <span>
                    {[block.filename, block.size > 0 ? formatBytes(block.size, language) : '']
                      .filter(Boolean)
                      .join(' · ')}
                  </span>
                  <span>
                    {text.blockedBy(block.by, block.reason)} · <RelativeTime iso={block.at} />
                  </span>
                </span>
              }
              trailing={
                <Button
                  size="sm"
                  loading={unblock.isPending && unblock.variables === block.id}
                  onClick={() => unblock.mutate(block.id)}
                >
                  {text.unblock}
                </Button>
              }
            />
          ))}
        </RowList>
      )}
    </Block>
  )
}
