# Como conectar um serviço que recebe dinheiro

*[In English](./gateways.md)*

Este guia é para quem quer que as agências recebam por outro serviço, como um banco ou uma empresa de pagamentos. O código que faz isso é um módulo pequeno, chamado de **conector**. O guia segue o [`modules/examplepay`](../modules/examplepay), um conector que funciona, de um serviço que não existe, e que você pode copiar. O guia geral é o [Como criar um módulo](./modules.pt-BR.md).

## Antes de começar

- **Você precisa de uma autorização por escrito.** O Core MKT não é de código aberto: a [licença](../LICENSE) não deixa ninguém usar o sistema, nem para testar, nem compilar um módulo com ele, antes de o dono concordar por escrito. Peça primeiro em uma [issue](https://github.com/adrianofreires/core-mkt/issues).
- **Você precisa de um ambiente de teste do serviço**, com uma chave que não recebe dinheiro de verdade. Sem ele, ninguém consegue provar que o conector funciona.
- **Confira se o serviço cabe.** A tabela diz o que um conector faz sozinho, e o que precisa antes de uma mudança no Core.

| O conector faz sozinho | Precisa antes de uma mudança no Core |
| --- | --- |
| Pix, boleto e cartão | Outra forma de pagar, como SEPA ou uma carteira digital |
| Cartão na página do serviço, por um link | Os campos do cartão dentro da página da agência. Hoje o Core só desenha o formulário do Stripe |
| Uma chave, enviada em um cabeçalho | Login da pessoa (OAuth), certificado ou assinatura de cada pedido |
| Pedidos e respostas em JSON, ou formulários no pedido | XML ou arquivos |
| Um aviso assinado em um cabeçalho | Um serviço que nunca avisa, porque o cliente esperaria até uma hora |
| Devolver dinheiro a quem pagou | Qualquer outro pedido que envie dinheiro. O Core nunca faz um |

## O que cada lado faz

| O conector diz | O Core faz |
| --- | --- |
| Os dois endereços do serviço, e onde a chave vai | Guarda a chave criptografada. Seu código nunca a vê |
| O que pedir, e como ler cada resposta | Faz os pedidos, com limite de tempo, só para esses endereços |
| Se um aviso veio mesmo do serviço | Recebe o aviso, e pergunta ao serviço o que aconteceu de verdade |
| Os textos, em inglês e em português | Desenha as configurações, a página onde o cliente paga e os e-mails |
| | Registra o pagamento, a taxa e a devolução no financeiro |
| | Deixa a agência escolher quem recebe cada forma, por empresa e por moeda |

Por isso um conector não tem tabela, tela nem rota. Ele é um arquivo de Go, o teste dele, o `module.json` e os textos.

## Passo a passo

### 1. Copie o exemplo

Você precisa do [ambiente de desenvolvimento](../README.md#local-development) funcionando. Neste guia, o serviço novo é o `mybank`:

```bash
cp -r modules/examplepay modules/mybank
mv modules/mybank/examplepay.go modules/mybank/mybank.go
mv modules/mybank/examplepay_test.go modules/mybank/mybank_test.go
grep -rl examplepay modules/mybank | xargs sed -i 's/examplepay/mybank/g'   # No Mac: sed -i ''
```

Os textos ainda dizem Example Pay: o passo 6 muda isso.

Coloque-o no [`modules.yaml`](../modules.yaml), como o [guia geral](./modules.pt-BR.md) mostra, e rode `go generate ./bootstrap`. O conector também pode ficar em outro repositório: nesse caso, `source` é o caminho do pacote de Go dele.

### 2. Descreva o serviço

`Gateways()` devolve um `sdk.Gateway`. Comece pelo que não muda: o nome, as moedas, as formas de pagar e os dois endereços, `Live` e `Test`.

- `IsTest` diz se uma chave é do ambiente de teste. Quando não der para saber, responda que sim.
- `Sign` dá o cabeçalho com a chave. **Nunca coloque a chave em um endereço nem no corpo do pedido.**
- `OnlyToday` é para um serviço que não conhece desconto, multa nem juros. Aí o Core pede o valor de cada dia.
- `NeedsDocument` é para um serviço que recusa um cliente sem documento.

### 3. Escreva as funções

| Função | O que faz |
| --- | --- |
| `Account` | Diz de quem é a chave, para a pessoa ver o nome antes de conectar |
| `Listen`, `Hears`, `Deafen` | Pedem os avisos ao serviço, conferem se ele ainda avisa e encerram os avisos |
| `Warned` | Confere a assinatura de um aviso, e devolve o ID da cobrança e mais nada |
| `Payer` | Cadastra o cliente, ou devolve um texto vazio |
| `Charge` | Cria a cobrança. Envie `Ref` como a sua referência, e devolva o ID do serviço |
| `Find` | Lê a cobrança de novo. **Tudo o que o Core registra vem daqui** |
| `Cancel` | Encerra uma cobrança que ninguém pagou |
| `Show` | Dá ao cliente o código, o número ou o link para pagar |
| `Refund` | Devolve dinheiro. Uma pessoa pediu, e o Core só pede uma vez |

Outras três são opcionais: `Ready` diz o que ainda falta na conta da agência, `Inside` tem o formulário do cartão dentro da página, e `Again` cobra as próximas faturas de quem autorizou. Deixe as três fora da primeira versão.

### 4. Diga em que situação a cobrança está

É a parte que perde dinheiro quando está errada.

| Situação | Quando |
| --- | --- |
| `GatewayWaits` | Ninguém pagou ainda |
| `GatewayComing` | O cliente pagou, e o dinheiro não está no saldo da agência. `Day` diz quando chega |
| `GatewayPaid` | O dinheiro está no saldo |
| `GatewayBack` | Tudo voltou para o cliente |
| `GatewayEnded` | Ninguém pagou, e ninguém pode mais pagar |
| `GatewayHeld` | Qualquer outra coisa, como uma compra contestada, **e toda situação que você não conhece** |

`Gross` é o que o cliente pagou, e `Fee` o que o serviço cobrou. Os dois ficam na menor unidade da moeda: 100,00 é `10000`. Alguns serviços enviam `100.00`, e outros contam as unidades de uma moeda de outro jeito, então teste cada moeda. Nunca calcule uma taxa que o serviço não informou.

### 5. Diga o que deu errado

Devolva o erro que `call.Do` deu, porque o Core já sabe o que cada um quer dizer: a chave está errada, o serviço está fora do ar ou o registro não existe. Quando o serviço recusar um pedido por um motivo que uma pessoa pode resolver, devolva um `sdk.Refusal` com um texto seu. Nunca coloque a resposta do serviço em um texto nem em um erro, porque ela pode ter dados do cliente.

### 6. Escreva os textos

`Gateway.Texts`, no [`sdk/gateway.go`](../sdk/gateway.go), lista todos, e o sistema não inicia enquanto faltar um. `_how` tem os passos para achar a chave, um em cada linha. `_cost_<forma>` diz quanto custa cada pagamento: escreva o que o serviço publica, e confira de novo de tempos em tempos.

### 7. Confira

```bash
go test ./modules/mybank
make certify MODULE=mybank
```

O seu próprio teste lê respostas copiadas da documentação do serviço, uma para cada situação, como faz o [`examplepay_test.go`](../modules/examplepay/examplepay_test.go).

A certificação finge ser um serviço que responde mal de todos os jeitos, e recusa um conector que:

- para o programa com uma resposta que não esperava;
- envia a chave fora do cabeçalho dela;
- envia duas vezes a mesma cobrança ou a mesma devolução;
- toma por pagamento uma resposta que não conhece;
- esconde que o serviço falhou, ou confunde chave errada com serviço fora do ar;
- trata como erro encerrar algo que já não existe;
- acredita em um aviso sem assinatura, ou com um segredo vazio;
- toma por verdadeira uma chave que não conhece.

### 8. Experimente com uma conta de teste de verdade

**A certificação não conhece o serviço.** Ela não tem como saber que um valor está cem vezes maior, nem que `paid` lá quer dizer outra coisa. Só uma conta de teste mostra isso. Ligue o módulo em **Configurações, Módulos**, conecte o serviço em **Configurações, Meios de pagamento** com a chave de teste, e faça tudo isto antes de qualquer agência usar:

1. Pague uma fatura por cada forma, e veja o valor, a taxa e o dia no financeiro.
2. Deixe uma vencer, e cancele outra.
3. Pague uma depois do vencimento, com a multa e os juros.
4. Devolva uma parte de um pagamento, e depois o resto.
5. Conteste um cartão, se o ambiente de teste permitir.
6. Desconecte o serviço, e veja que ele para de avisar.

O serviço avisa um endereço da internet com `https`, então para ver os avisos você precisa de uma instalação que ele alcance. No seu computador o Core ainda encontra os pagamentos sozinho, mas só depois de alguns minutos.

## Envie

Abra um pull request com o conector, os testes dele e o que você conferiu na conta de teste, sem nenhuma chave. Um serviço muda de tempos em tempos o que aceita, então diga quem cuida do conector a partir daí.
