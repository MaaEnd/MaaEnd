package iconrecognition

// ItemFilter 是 storageKind:categoryType 形式的候选过滤器。
type ItemFilter string

// ItemNormalFilters 提供 Normal 存储下的合法分类过滤器。
type ItemNormalFilters struct {
	Any            ItemFilter
	Ore            ItemFilter
	Plant          ItemFilter
	Product        ItemFilter
	Doodad         ItemFilter
	Nurturance     ItemFilter
	Usable         ItemFilter
	Producer       ItemFilter
	PortableDevice ItemFilter
}

// ItemValuableDepotFilters 提供 ValuableDepot 存储下的合法分类过滤器。
type ItemValuableDepotFilters struct {
	Any            ItemFilter
	CommercialItem ItemFilter
	SpecialItem    ItemFilter
	Weapon         ItemFilter
}

// ItemYuanyuanManorFilters 提供 YuanyuanManor 存储下的合法分类过滤器。
type ItemYuanyuanManorFilters struct {
	Any   ItemFilter
	Dish  ItemFilter
	Drink ItemFilter
}

// ItemIsolateFilters 提供 Isolate 存储下的合法分类过滤器。
type ItemIsolateFilters struct {
	Any           ItemFilter
	AdventureExp  ItemFilter
	BPExp         ItemFilter
	Diamond       ItemFilter
	DomainGold    ItemFilter
	Gold          ItemFilter
	Originium     ItemFilter
	SpaceshipGold ItemFilter
	WeaponGold    ItemFilter
}

// ItemStorageFilters 是 IconRecognition:Item 合法 storageKind:categoryType 过滤器的命名空间。
type ItemStorageFilters struct {
	Normal        ItemNormalFilters
	ValuableDepot ItemValuableDepotFilters
	YuanyuanManor ItemYuanyuanManorFilters
	Isolate       ItemIsolateFilters
}

// ItemStorageFilter 创建不允许非法 storage/category 组合的字面量式过滤器访问。
func ItemStorageFilter() ItemStorageFilters {
	return ItemStorageFilters{
		Normal: ItemNormalFilters{
			Any:            ItemFilter("Normal:*"),
			Ore:            ItemFilter("Normal:Ore"),
			Plant:          ItemFilter("Normal:Plant"),
			Product:        ItemFilter("Normal:Product"),
			Doodad:         ItemFilter("Normal:Doodad"),
			Nurturance:     ItemFilter("Normal:Nurturance"),
			Usable:         ItemFilter("Normal:Usable"),
			Producer:       ItemFilter("Normal:Producer"),
			PortableDevice: ItemFilter("Normal:PortableDevice"),
		},
		ValuableDepot: ItemValuableDepotFilters{
			Any:            ItemFilter("ValuableDepot:*"),
			CommercialItem: ItemFilter("ValuableDepot:CommercialItem"),
			SpecialItem:    ItemFilter("ValuableDepot:SpecialItem"),
			Weapon:         ItemFilter("ValuableDepot:Weapon"),
		},
		YuanyuanManor: ItemYuanyuanManorFilters{
			Any:   ItemFilter("YuanyuanManor:*"),
			Dish:  ItemFilter("YuanyuanManor:Dish"),
			Drink: ItemFilter("YuanyuanManor:Drink"),
		},
		Isolate: ItemIsolateFilters{
			Any:           ItemFilter("Isolate:*"),
			AdventureExp:  ItemFilter("Isolate:AdventureExp"),
			BPExp:         ItemFilter("Isolate:BPExp"),
			Diamond:       ItemFilter("Isolate:Diamond"),
			DomainGold:    ItemFilter("Isolate:DomainGold"),
			Gold:          ItemFilter("Isolate:Gold"),
			Originium:     ItemFilter("Isolate:Originium"),
			SpaceshipGold: ItemFilter("Isolate:SpaceshipGold"),
			WeaponGold:    ItemFilter("Isolate:WeaponGold"),
		},
	}
}
