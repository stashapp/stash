import * as GQL from "src/core/generated-graphql";

interface ISceneLockableFieldInfo {
  // locale id of the field name
  messageID: string;
  // key of the field in the scene edit form and update inputs
  inputKey: keyof GQL.SceneUpdateInput;
  // key of the field in a scraped scene, when it can be scraped
  scrapedKey?: keyof GQL.ScrapedScene;
  // field name used by the scene tagger
  taggerName: string;
}

// how each lockable scene field appears across the UI
export const sceneLockableFields: Record<
  GQL.SceneLockableField,
  ISceneLockableFieldInfo
> = {
  [GQL.SceneLockableField.Title]: {
    messageID: "title",
    inputKey: "title",
    scrapedKey: "title",
    taggerName: "title",
  },
  [GQL.SceneLockableField.Code]: {
    messageID: "scene_code",
    inputKey: "code",
    scrapedKey: "code",
    taggerName: "code",
  },
  [GQL.SceneLockableField.Details]: {
    messageID: "details",
    inputKey: "details",
    scrapedKey: "details",
    taggerName: "details",
  },
  [GQL.SceneLockableField.Director]: {
    messageID: "director",
    inputKey: "director",
    scrapedKey: "director",
    taggerName: "director",
  },
  [GQL.SceneLockableField.Date]: {
    messageID: "date",
    inputKey: "date",
    scrapedKey: "date",
    taggerName: "date",
  },
  [GQL.SceneLockableField.ProductionDate]: {
    messageID: "production_date",
    inputKey: "production_date",
    scrapedKey: "production_date",
    taggerName: "production_date",
  },
  [GQL.SceneLockableField.Studio]: {
    messageID: "studio",
    inputKey: "studio_id",
    scrapedKey: "studio",
    taggerName: "studio",
  },
  [GQL.SceneLockableField.Urls]: {
    messageID: "urls",
    inputKey: "urls",
    scrapedKey: "urls",
    taggerName: "url",
  },
  [GQL.SceneLockableField.Performers]: {
    messageID: "performers",
    inputKey: "performer_ids",
    scrapedKey: "performers",
    taggerName: "performers",
  },
  [GQL.SceneLockableField.Tags]: {
    messageID: "tags",
    inputKey: "tag_ids",
    scrapedKey: "tags",
    taggerName: "tags",
  },
  [GQL.SceneLockableField.Groups]: {
    messageID: "groups",
    inputKey: "groups",
    scrapedKey: "groups",
    taggerName: "groups",
  },
  [GQL.SceneLockableField.Galleries]: {
    messageID: "galleries",
    inputKey: "gallery_ids",
    taggerName: "galleries",
  },
};
