import {readFileSync, writeFileSync} from "node:fs";
import {resolve} from "node:path";

import {applyEdits, modify} from "jsonc-parser";
import {format, resolveConfig} from "prettier";

import {parseJsonc} from "../jsonc.mjs";
import {repoRoot} from "../utils/paths.mjs";

const locales = [
    "zh_cn",
    "zh_tw",
    "en_us",
    "ja_jp",
    "ko_kr",
];
const task = parseFile(resolve(repoRoot, "assets/tasks/OperatorGrowth.json"));
const characterJson = parseFile(resolve(repoRoot, "assets/data/IconRecognition/recognition_characters.json"));

function englishPattern(value) {
    return `(?i)${value.replace(/([.*+?^${}()|[\]\\])/g, "\\$1").replace(/\s+/g, "\\s*")}`;
}

function caseName(value) {
    return value.replaceAll(" ", "");
}

function parseFile(path) {
    const text = readFileSync(path, "utf8");
    return {path, text, value: parseJsonc(text, path)};
}

function insert(document, path, value) {
    document.text = applyEdits(
        document.text,
        modify(document.text, path, value, {
            formattingOptions: {insertSpaces: true, tabSize: 4, eol: "\n"},
            isArrayInsertion: true,
        }),
    );
    document.value = parseJsonc(document.text, document.path);
}

async function generateOperatorGrowthOptions() {
    const characters = characterJson.value;
    const options = task.value.option.OperatorGrowthOperator;
    const localesByName = Object.fromEntries(
        locales.map((locale) => [
            locale,
            parseFile(resolve(repoRoot, `assets/locales/interface/${locale}.json`)).value,
        ]),
    );
    // 管理员男女形态共用 chr_0002_endminm 选项。
    const ids = Object.keys(characters).filter(
        (id) =>
            id !== "chr_0003_endminf" &&
            !options.cases.some((item) => item.label === `$iconRecognition.character.name.${id}`),
    );

    let added = 0;
    for (const id of ids) {
        const label = `$iconRecognition.character.name.${id}`;
        if (options.cases.some((item) => item.label === label)) {
            continue;
        }
        const names = locales.map((locale) => localesByName[locale][label.slice(1)]);
        if (names.some((name) => typeof name !== "string" || !name.trim())) {
            throw new Error(`${id} 缺少五语 iconRecognition 名称，未写入文件`);
        }
        const name = caseName(names[2]);
        const expected = names.map((value, index) => (index === 2 ? englishPattern(value) : value));
        insert(
            task,
            [
                "option",
                "OperatorGrowthOperator",
                "cases",
                0,
            ],
            {
                name,
                label,
                pipeline_override: {
                    OperatorGrowthTargetAvatar: {
                        recognition: {
                            param: {
                                custom_recognition_param: {
                                    grid_type: "character_sidebar",
                                    char_ids: [id],
                                },
                            },
                        },
                    },
                    OperatorGrowthTargetName: {
                        recognition: {param: {expected}},
                    },
                },
            },
        );
        added += 1;
    }

    if (added === 0) {
        console.log("[OperatorGrowth] 没有新增选项");
        return;
    }
    const text = await format(task.text, {
        ...(await resolveConfig(task.path)),
        filepath: task.path,
    });
    writeFileSync(task.path, text, "utf8");
    console.log(`[OperatorGrowth] 已新增 ${added} 个培养选项`);
}

try {
    await generateOperatorGrowthOptions();
} catch (error) {
    console.error(`[OperatorGrowth] ${error.message}`);
    process.exitCode = 1;
}
