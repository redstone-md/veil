import { Badge } from '@/shared/ui/badge';

/** A user's tags as small badges. */
export function TagBadges({ tags }: { tags: string[] }) {
  return (
    <span className="flex flex-wrap gap-1">
      {tags.map((t) => (
        <Badge key={t} variant="secondary" className="h-4 px-1.5 text-[10px]">
          {t}
        </Badge>
      ))}
    </span>
  );
}
