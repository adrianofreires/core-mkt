# Backups: guardar as chaves, testar e recuperar

*[In English](./backups.md)*

Para quem já envia os backups para um armazenamento, como explicam o [guia do Portainer](./install-portainer.pt-BR.md#backups) e o [outro guia](./install.pt-BR.md). Na segunda instalação, os comandos começam com `./core-mkt run`, menos `backup`, `fetch` e `restore`, que começam com `./core-mkt`.

**Perder a chave privada só é grave quando o servidor também se perde.** Com o servidor funcionando, você cria outro par de chaves em alguns minutos e não perde nenhum dado. Por isso o teste mensal importa: ele descobre uma chave perdida enquanto ainda há tempo.

| O que se perdeu | O servidor funciona | O servidor se perdeu |
| --- | --- | --- |
| Chave privada (`AGE-SECRET-KEY-1...`) | Nada. [Troque o par](#quando-a-chave-privada-se-perdeu). | **Ninguém mais abre os backups do armazenamento.** |
| `VAULT_KEYS` | Copie de novo das variáveis do servidor. | Os dados voltam. Os segundos fatores e as senhas do cofre de acessos se perdem. |
| Chave do armazenamento | Crie outra lá e troque nas variáveis. | Crie outra lá. |
| Conta do armazenamento | Recupere pelo e-mail dela. | Sem ela, não há de onde trazer o backup. |

## Guardar as chaves em dois lugares

Um lugar só não basta, porque o próprio gerenciador de senhas pode ficar inacessível.

1. No gerenciador de senhas, crie **um item só** com a chave privada e a pública, juntas, com a data; a `VAULT_KEYS`; as outras variáveis do servidor; e o e-mail e os códigos de recuperação da conta do armazenamento.
2. Imprima a chave privada e a `VAULT_KEYS`, com a data. Confira o papel letra por letra e guarde trancado, fora do escritório.
3. Se outra pessoa responde pela agência quando você não está, diga a ela onde está o papel.
4. Ao trocar uma chave, atualize os dois lugares no mesmo dia. Marque a antiga como antiga, com a data, em vez de apagar.

**Nunca guarde a chave privada no servidor, no Portainer, em um e-mail ou em uma conversa.** Quem invadir o servidor não pode conseguir ler os backups que já saíram.

## Testar todo mês

O [`deploy/try-backup`](../deploy/try-backup) traz o backup mais recente do armazenamento, abre, restaura em um banco que só existe durante o teste e conta o que voltou. Ele não toca no servidor e só lê do armazenamento. Faça uma vez por mês e sempre que trocar uma chave.

Ele precisa do Docker e de cerca de 1 GB de memória livre. No seu computador, e não no servidor:

```bash
curl -fsSLO https://raw.githubusercontent.com/adrianofreires/core-mkt/main/deploy/try-backup
bash try-backup
```

Ele pede as variáveis `BACKUP_*`, a chave privada e a `VAULT_KEYS`. **Copie as chaves de onde você as guarda, e não do servidor:** é isso que prova que a sua cópia serve. As secretas não aparecem enquanto você cola.

| O que ele diz | O que fazer |
| --- | --- |
| `CAME BACK` ("voltou") | Compare os números com o sistema e confira se a data no nome do backup é de hoje ou de ontem. |
| `another pair of keys made it` | A chave privada é de outro par. Procure a certa, ou [troque o par](#quando-a-chave-privada-se-perdeu). |
| `VAULT_KEYS does not open the secrets` | A sua cópia não é a do servidor. Copie de novo das variáveis, nos dois lugares. |
| `the storage did not answer` | O endereço, o bucket ou a chave do armazenamento está errado. |

Se o backup mais recente tem vários dias, eles pararam de sair do servidor: veja o registro do operador. O teste prova o banco, e não os arquivos dos clientes, que têm [a própria cópia](./install-portainer.pt-BR.md#6-arquivos).

Para testar uma atualização, ou para abrir o sistema com os dados de um backup, veja [Testar um backup no seu computador](./install-portainer.pt-BR.md#testar-um-backup-no-seu-computador).

## Quando a chave privada se perdeu

Só com o servidor funcionando. Os backups que já estão no armazenamento continuam fechados e saem com a regra de dias dele.

1. No console do `core-mkt_operator`, rode isto **uma vez só**, porque cada vez cria um par diferente:

   ```bash
   core-mkt backup:key
   ```

2. **Antes de qualquer outra coisa**, guarde a chave privada e a pública, com a data, nos dois lugares.
3. Nas variáveis do servidor, troque só a `BACKUP_PUBLIC_KEY` pela pública nova e atualize a stack, ou rode `./core-mkt start` na outra instalação. Não mexa na `VAULT_KEYS`.
4. Abra o console de novo, porque o contêiner é outro, e envie um backup:

   ```bash
   core-mkt backup
   ```

5. Rode o teste acima com a chave privada nova. **A troca só termina quando ele diz `CAME BACK`.**

## Quando o servidor se perdeu

1. Instale o sistema em outro servidor, com as variáveis que você guardou, como no guia da sua instalação. A `VAULT_KEYS` e as `BACKUP_*` precisam ser as antigas.
2. Liste os backups do armazenamento:

   ```bash
   core-mkt backup:list
   ```

3. Escolha o último **de antes da perda**. Olhe a data, e não só a ordem: o servidor novo pode já ter enviado um backup do banco vazio dele.
4. Traga o escolhido. O comando pede a chave privada e diz o nome para o próximo passo:

   ```bash
   core-mkt fetch core-mkt-20260131T030000.dump
   ```

5. Restaure, como em [Restaurar um backup](./install-portainer.pt-BR.md#restaurar-um-backup).
6. Aponte o DNS para o servidor novo, entre e procure os seus clientes.
