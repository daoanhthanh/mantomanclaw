import { useState, useEffect } from "react";
import { useTranslation } from "react-i18next";
import { ShieldAlert } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import type { AgentData } from "@/types/agent";
import { applyDmGuard, parseToolList, readDmGuard } from "./dm-guard-utils";

interface Props {
  agent: AgentData;
  onUpdate: (updates: Record<string, unknown>) => Promise<void>;
}

export function DmGuardSection({ agent, onUpdate }: Props) {
  const { t } = useTranslation("agents");
  const saved = readDmGuard(agent.other_config);

  const [enabled, setEnabled] = useState(saved.enabled);
  const [allowedText, setAllowedText] = useState(saved.allowedTools.join("\n"));
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    const next = readDmGuard(agent.other_config);
    setEnabled(next.enabled);
    setAllowedText(next.allowedTools.join("\n"));
  }, [agent.other_config]);

  const allowedTools = parseToolList(allowedText);
  const dirty =
    enabled !== saved.enabled ||
    (enabled && JSON.stringify(allowedTools) !== JSON.stringify(saved.allowedTools));

  const handleSave = async () => {
    setSaving(true);
    try {
      // Same read-modify-write as the other other_config sections: only the two
      // DM guard keys change, every other key is carried over untouched.
      await onUpdate({
        other_config: applyDmGuard(agent.other_config, { enabled, allowedTools }),
      });
    } catch {
      // toast shown by hook
    } finally {
      setSaving(false);
    }
  };

  return (
    <section className="space-y-3 rounded-lg border p-3 sm:p-4">
      <div className="flex items-center justify-between gap-4">
        <div className="flex items-center gap-2">
          <ShieldAlert className="h-4 w-4 text-orange-500 shrink-0" />
          <div className="space-y-0.5">
            <Label htmlFor="dm-read-only" className="text-sm font-medium cursor-pointer">
              {t("detail.dmGuard.title")}
            </Label>
            <p className="text-xs text-muted-foreground">{t("detail.dmGuard.hint")}</p>
          </div>
        </div>
        <div className="flex items-center gap-3">
          {dirty && (
            <Button size="xs" onClick={handleSave} disabled={saving}>
              {saving ? t("general.saving") : t("general.saveChanges")}
            </Button>
          )}
          <Switch id="dm-read-only" checked={enabled} onCheckedChange={setEnabled} />
        </div>
      </div>

      {enabled && (
        <div className="space-y-1.5">
          <Label htmlFor="dm-allowed-tools" className="text-xs font-medium">
            {t("detail.dmGuard.allowedLabel")}
          </Label>
          <Textarea
            id="dm-allowed-tools"
            value={allowedText}
            onChange={(e) => setAllowedText(e.target.value)}
            placeholder={t("detail.dmGuard.allowedPlaceholder")}
            rows={3}
            className="text-base md:text-sm font-mono"
          />
          <p className="text-xs-plus text-muted-foreground">{t("detail.dmGuard.allowedHint")}</p>
        </div>
      )}
    </section>
  );
}
