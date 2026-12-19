import React from "react";
import { Composition } from "remotion";
import { Changes, CHANGES_FRAMES } from "./scenes/Changes";
import { DEPLOY_FRAMES, DeployAgs, DeployCloud, DeployDocker, DeployE2b, DeployKubernetes } from "./scenes/Deploy";
import { GitAuth, GITAUTH_FRAMES } from "./scenes/GitAuth";
import { Lifecycle, LIFECYCLE_FRAMES } from "./scenes/Lifecycle";
import { ModelChain, MODELCHAIN_FRAMES } from "./scenes/ModelChain";
import { Preview, PREVIEW_FRAMES } from "./scenes/Preview";
import { References, REFERENCES_FRAMES } from "./scenes/References";
import { S3Backup, S3BACKUP_FRAMES } from "./scenes/S3Backup";
import { QuickStart, QUICKSTART_FRAMES } from "./scenes/QuickStart";
import { Conversation, CONVERSATION_FRAMES } from "./scenes/Conversation";
import { Ssh, SSH_FRAMES } from "./scenes/Ssh";
import { Transport, TRANSPORT_FRAMES } from "./scenes/Transport";

export const scenes = [
  { id: "quickstart", component: QuickStart, frames: QUICKSTART_FRAMES },
  { id: "conversation", component: Conversation, frames: CONVERSATION_FRAMES },
  { id: "transport", component: Transport, frames: TRANSPORT_FRAMES },
  { id: "lifecycle", component: Lifecycle, frames: LIFECYCLE_FRAMES },
  { id: "ssh", component: Ssh, frames: SSH_FRAMES },
  { id: "references", component: References, frames: REFERENCES_FRAMES },
  { id: "changes", component: Changes, frames: CHANGES_FRAMES },
  { id: "s3backup", component: S3Backup, frames: S3BACKUP_FRAMES },
  { id: "preview", component: Preview, frames: PREVIEW_FRAMES },
  { id: "gitauth", component: GitAuth, frames: GITAUTH_FRAMES },
  { id: "modelchain", component: ModelChain, frames: MODELCHAIN_FRAMES },
  { id: "deploy-docker", component: DeployDocker, frames: DEPLOY_FRAMES },
  { id: "deploy-k8s", component: DeployKubernetes, frames: DEPLOY_FRAMES },
  { id: "deploy-e2b", component: DeployE2b, frames: DEPLOY_FRAMES },
  { id: "deploy-ags", component: DeployAgs, frames: DEPLOY_FRAMES },
  { id: "deploy-cloud", component: DeployCloud, frames: DEPLOY_FRAMES },
];

export const Root: React.FC = () => (
  <>
    {scenes.flatMap(({ id, component, frames }) => (["zh", "en"] as const).map(lang => (
      <Composition key={`${id}-${lang}`} id={`${id}-${lang}`} component={component as React.FC<{ lang: "zh" | "en" }>}
        durationInFrames={frames} fps={30} width={1920} height={1080} defaultProps={{ lang }} />
    )))}
  </>
);
