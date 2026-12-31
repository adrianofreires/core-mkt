package contracts

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The pieces of each service (EM-106), such as 8 per month to a social network. What the contract has in all is always their
// sum, so a service that leaves takes its own with it.

// channelsOf names the channels of the tasks. Without the module that has them, there is none.
func channelsOf(ctx context.Context, tx sdk.Tx) (map[string]string, error) {
	all, err := tx.Names(ctx, channelsKey)
	names := map[string]string{}
	for _, one := range all {
		names[one.Value] = one.Name
	}

	return names, err
}

// channelOptions are the channels in use, and those that some services already have.
func channelOptions(ctx context.Context, tx sdk.Tx, lines []sdk.DealLine) ([]sdk.Option, error) {
	names, err := tx.Names(ctx, channelsKey)
	if err != nil {
		return nil, err
	}
	had, options := sdk.PiecesOf(lines), []sdk.Option{}
	for _, one := range names {
		if !one.Off || slices.ContainsFunc(had, func(p sdk.DealPieces) bool { return p.Channel == one.Value }) {
			options = append(options, sdk.Option{Value: one.Value, Text: one.Name, Icon: sdk.ChannelIcon(one.Value, one.Name)})
		}
	}
	for _, one := range had {
		if !slices.ContainsFunc(names, func(i sdk.ListItem) bool { return i.Value == one.Channel }) {
			options = append(options, sdk.Option{Value: one.Channel, Text: one.Name, Icon: sdk.ChannelIcon(one.Channel, one.Name)})
		}
	}

	return options, nil
}

func (c contract) countsPieces() bool {
	has := func(deal sdk.Deal) bool {
		return slices.ContainsFunc(deal.Lines, func(line sdk.DealLine) bool { return len(line.Pieces) > 0 })
	}

	return has(c.Deal) || slices.ContainsFunc(c.Later, has)
}

// calledNow is the name of a channel now or, when nobody knows it anymore, the one of the day when somebody wrote it.
func calledNow(one sdk.DealPieces, names map[string]string) string {
	if name, ok := names[one.Channel]; ok {
		return name
	}

	return one.Name
}

func piecesCell(all []sdk.DealPieces, names map[string]string) sdk.Cell {
	list := []sdk.Amount{}
	for _, one := range all {
		name := calledNow(one, names)
		list = append(list, sdk.Amount{Text: name, Icon: sdk.ChannelIcon(one.Channel, name), Count: one.Count})
	}

	return sdk.AmountsCell(list)
}

// said is for a spreadsheet, as in "Instagram 8; TikTok 4".
func (l lookup) said(all []sdk.DealPieces) string {
	text := []string{}
	for _, one := range all {
		text = append(text, calledNow(one, l.channels)+" "+strconv.Itoa(one.Count))
	}

	return strings.Join(text, "; ")
}

// pieces is what the agency delivers every month, by channel.
func (l lookup) pieces(all []sdk.DealPieces) sdk.Panel {
	grid, total := &sdk.Grid{Columns: []sdk.Column{{Label: "contracts.contract.channel"}, {Label: "contracts.contract.per_month"}}, Rows: []sdk.GridLine{}}, 0
	for _, one := range all {
		channel := sdk.TextCell(calledNow(one, l.channels))
		channel.Icon = sdk.ChannelIcon(one.Channel, channel.Text)
		grid.Rows, total = append(grid.Rows, sdk.GridLine{Cells: []sdk.Cell{channel, sdk.NumberCell(int64(one.Count))}}), total+one.Count
	}
	if len(all) > 1 {
		grid.Foot = []sdk.Fact{{Label: "contracts.sum.pieces", Cell: sdk.NumberCell(int64(total))}}
	}

	return sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.contract.pieces", Table: grid}
}
